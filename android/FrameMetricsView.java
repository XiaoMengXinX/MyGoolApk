package com.lemonfish.mygoolapk;

import android.app.Activity;
import android.content.Context;
import android.content.ContextWrapper;
import android.os.Build;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.Process;
import android.view.Display;
import android.view.FrameMetrics;
import android.view.View;
import android.view.Window;

/**
 * Reports the window's FrameMetrics in batches while it is attached. The app
 * attaches it only while the performance log is on. A still screen renders
 * no frames, so it reports nothing.
 */
public final class FrameMetricsView extends View {
    public interface OnFramesListener {
        void onFrames(String batch);
    }

    private static final int SAMPLE_CAP = 256;
    private static final long FLUSH_DELAY_MS = 2_000L;
    private static final long ACTIVE_GAP_NS = 100_000_000L; // 100ms

    private OnFramesListener listener;
    private Window attachedWindow;
    private Collector collector;
    private String page = "startup";

    private static final class Stage {
        final String name;
        final int metric;
        int samples;
        long sumNs;
        long maxNs;

        Stage(String name, int metric) {
            this.name = name;
            this.metric = metric;
        }

        long record(FrameMetrics metrics) {
            long ns = metrics.getMetric(metric);
            if (ns < 0) return 0;
            samples++;
            sumNs += ns;
            maxNs = Math.max(maxNs, ns);
            return ns;
        }

        void drain(StringBuilder sb) {
            if (samples == 0) return;
            sb.append('|').append(name).append(',').append(samples)
                .append(',').append(sumNs / 1000).append(',').append(maxNs / 1000);
            samples = 0;
            sumNs = maxNs = 0;
        }
    }

    public void setPage(String value) {
        if (value == null || value.isEmpty() || page.equals(value)) return;
        page = value;
        Collector active = collector;
        if (active != null) active.handler.post(() -> active.changePage(value));
    }

    public FrameMetricsView(Context context) {
        super(context);
        setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_NO);
    }

    public void setOnFramesListener(OnFramesListener listener) {
        this.listener = listener;
    }

    @Override protected void onAttachedToWindow() {
        super.onAttachedToWindow();
        startListening();
    }

    @Override protected void onDetachedFromWindow() {
        stopListening();
        super.onDetachedFromWindow();
    }

    private void startListening() {
        if (attachedWindow != null) return;
        Window window = findWindow();
        if (window == null) return;

        float hz = 60f;
        Display display = getDisplay();
        if (display != null && display.getRefreshRate() >= 1f) {
            hz = display.getRefreshRate();
        }
        HandlerThread thread = new HandlerThread("mga-frame-metrics", Process.THREAD_PRIORITY_BACKGROUND);
        thread.start();
        Collector next = new Collector(new Handler(thread.getLooper()), page, hz);
        try {
            window.addOnFrameMetricsAvailableListener(next, next.handler);
        } catch (IllegalStateException e) {
            thread.quitSafely();
            return;
        }
        attachedWindow = window;
        collector = next;
    }

    private void stopListening() {
        if (collector == null) return;
        Collector old = collector;
        collector = null;
        try {
            attachedWindow.removeOnFrameMetricsAvailableListener(old);
        } catch (IllegalArgumentException ignored) {
            // Already detached by the system.
        }
        attachedWindow = null;
        old.handler.post(old::flush);
        old.handler.getLooper().quitSafely();
    }

    private Window findWindow() {
        Context context = getContext();
        while (context instanceof ContextWrapper && !(context instanceof Activity)) {
            context = ((ContextWrapper) context).getBaseContext();
        }
        return context instanceof Activity ? ((Activity) context).getWindow() : null;
    }

    // Each attachment drains its own batches on its handler, even across a quick reattach.
    private final class Collector implements Window.OnFrameMetricsAvailableListener {
        private final Handler handler;
        private final long fallbackBudgetNs;
        private int count;
        private int jank;
        private int lost; // frames whose metrics the system dropped before reporting them
        private long hitchNs;
        private long activeSpanNs;
        private int activeIntervals;
        private long lastVsyncNs;
        private long maxTotalNs;
        private long maxUiNs;
        private String page;
        private final Stage[] stages = {
            new Stage("delay", FrameMetrics.UNKNOWN_DELAY_DURATION),
            new Stage("input", FrameMetrics.INPUT_HANDLING_DURATION),
            new Stage("anim", FrameMetrics.ANIMATION_DURATION),
            new Stage("layout", FrameMetrics.LAYOUT_MEASURE_DURATION),
            new Stage("draw", FrameMetrics.DRAW_DURATION),
            new Stage("sync", FrameMetrics.SYNC_DURATION),
            new Stage("issue", FrameMetrics.COMMAND_ISSUE_DURATION),
            new Stage("swap", FrameMetrics.SWAP_BUFFERS_DURATION),
            new Stage("gpu", FrameMetrics.GPU_DURATION)
        };
        private final int[] totalTenths = new int[SAMPLE_CAP];
        private final int[] uiTenths = new int[SAMPLE_CAP];
        private boolean flushScheduled;

        private final Runnable flushTask = this::flush;

        Collector(Handler handler, String page, float hz) {
            this.handler = handler;
            this.page = page;
            fallbackBudgetNs = (long) (1_000_000_000.0 / hz);
        }

        void changePage(String value) {
            flush();
            page = value;
            lastVsyncNs = 0;
        }

        @Override public void onFrameMetricsAvailable(Window window, FrameMetrics metrics, int dropCount) {
            if (metrics.getMetric(FrameMetrics.FIRST_DRAW_FRAME) == 1) {
                return;
            }
            long total = metrics.getMetric(FrameMetrics.TOTAL_DURATION);
            if (total <= 0) {
                return;
            }
            long deadline = 0L;
            if (Build.VERSION.SDK_INT >= 31) {
                deadline = metrics.getMetric(FrameMetrics.DEADLINE);
            }
            if (deadline <= 0) {
                deadline = fallbackBudgetNs;
            }

            long ui = 0;
            for (Stage stage : stages) {
                if (stage.metric == FrameMetrics.GPU_DURATION && Build.VERSION.SDK_INT < 31) continue;
                long ns = stage.record(metrics);
                if (stage.metric <= FrameMetrics.DRAW_DURATION) ui += ns;
            }
            // A full batch is flushed below, so count is always a free slot.
            totalTenths[count] = (int) Math.min(Integer.MAX_VALUE, (total + 50_000L) / 100_000L);
            uiTenths[count] = (int) Math.min(Integer.MAX_VALUE, (ui + 50_000L) / 100_000L);
            count++;
            if (total > deadline) {
                jank++;
                hitchNs += (total - deadline);
            }
            if (dropCount > 0) {
                lost += dropCount;
            }
            if (total > maxTotalNs) maxTotalNs = total;
            if (ui > maxUiNs) maxUiNs = ui;

            long vsync = metrics.getMetric(FrameMetrics.INTENDED_VSYNC_TIMESTAMP);
            if (vsync > 0) {
                if (lastVsyncNs > 0) {
                    long dt = vsync - lastVsyncNs;
                    if (dt > 0 && dt <= ACTIVE_GAP_NS) {
                        activeSpanNs += dt;
                        activeIntervals++;
                    }
                }
                lastVsyncNs = vsync;
            }

            if (count == SAMPLE_CAP) {
                flush();
            } else if (!flushScheduled) {
                flushScheduled = true;
                handler.postDelayed(flushTask, FLUSH_DELAY_MS);
            }
        }

        private void flush() {
            if (flushScheduled) handler.removeCallbacks(flushTask);
            flushScheduled = false;
            if (count == 0) return;

            StringBuilder sb = new StringBuilder(320 + count * 8);
            sb.append(page).append('|').append(count).append(',')
                .append(jank).append(',')
                .append(lost).append(',')
                .append(hitchNs / 1_000L).append(',')
                .append(activeSpanNs / 1_000L).append(',')
                .append(activeIntervals).append(',')
                .append(maxTotalNs / 1_000L).append(',')
                .append(maxUiNs / 1_000L).append('|');
            for (int i = 0; i < count; i++) {
                if (i > 0) sb.append(',');
                sb.append(totalTenths[i]);
            }
            sb.append('|');
            for (int i = 0; i < count; i++) {
                if (i > 0) sb.append(',');
                sb.append(uiTenths[i]);
            }

            count = 0;
            jank = 0;
            lost = 0;
            hitchNs = 0;
            activeSpanNs = 0;
            activeIntervals = 0;
            maxTotalNs = 0;
            maxUiNs = 0;
            for (Stage stage : stages) stage.drain(sb);
            String payload = sb.toString();
            post(() -> {
                if (listener != null) listener.onFrames(payload);
            });
        }
    }
}
