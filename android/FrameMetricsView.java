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
    private HandlerThread metricsThread;
    private Handler metricsHandler;
    private long fallbackBudgetNs = 16_666_667L;

    private final Object metricsLock = new Object();

    // Guarded by metricsLock.
    private int count;
    private int jank;
    private int lost; // frames whose metrics the system dropped before reporting them
    private long hitchNs;
    private long activeSpanNs;
    private int activeIntervals;
    private long lastVsyncNs;
    private long maxTotalNs;
    private long maxUiNs;
    private long maxSyncNs;
    private long maxGpuNs;
    private final int[] totalTenths = new int[SAMPLE_CAP];
    private final int[] uiTenths = new int[SAMPLE_CAP];
    private boolean flushScheduled;

    private final Runnable flushTask = this::flushOnMetricsThread;

    private final Window.OnFrameMetricsAvailableListener metricsListener =
        (window, metrics, dropCountSinceLastInvocation) -> onFrame(metrics, dropCountSinceLastInvocation);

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
        fallbackBudgetNs = (long) (1_000_000_000.0 / hz);

        HandlerThread thread = new HandlerThread("mga-frame-metrics", Process.THREAD_PRIORITY_BACKGROUND);
        thread.start();
        Handler handler = new Handler(thread.getLooper());
        try {
            window.addOnFrameMetricsAvailableListener(metricsListener, handler);
        } catch (IllegalStateException e) {
            thread.quitSafely();
            return;
        }
        attachedWindow = window;
        metricsThread = thread;
        metricsHandler = handler;
    }

    private void stopListening() {
        Window window = attachedWindow;
        HandlerThread thread = metricsThread;
        Handler handler = metricsHandler;
        attachedWindow = null;
        metricsThread = null;
        metricsHandler = null;
        if (window != null) {
            try {
                window.removeOnFrameMetricsAvailableListener(metricsListener);
            } catch (IllegalArgumentException ignored) {
                // Already detached by the system.
            }
        }
        if (handler != null) {
            handler.removeCallbacks(flushTask);
            handler.post(() -> {
                flushOnMetricsThread();
                synchronized (metricsLock) {
                    lastVsyncNs = 0;
                }
                if (thread != null) thread.quitSafely();
            });
        } else if (thread != null) {
            thread.quitSafely();
        }
    }

    private Window findWindow() {
        Context context = getContext();
        while (context instanceof ContextWrapper && !(context instanceof Activity)) {
            context = ((ContextWrapper) context).getBaseContext();
        }
        return context instanceof Activity ? ((Activity) context).getWindow() : null;
    }

    private static long pos(long v) {
        return v > 0 ? v : 0L;
    }

    private void onFrame(FrameMetrics metrics, int dropCount) {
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

        long ui = pos(metrics.getMetric(FrameMetrics.UNKNOWN_DELAY_DURATION))
            + pos(metrics.getMetric(FrameMetrics.INPUT_HANDLING_DURATION))
            + pos(metrics.getMetric(FrameMetrics.ANIMATION_DURATION))
            + pos(metrics.getMetric(FrameMetrics.LAYOUT_MEASURE_DURATION))
            + pos(metrics.getMetric(FrameMetrics.DRAW_DURATION));
        long sync = pos(metrics.getMetric(FrameMetrics.SYNC_DURATION));
        long gpu = pos(metrics.getMetric(FrameMetrics.COMMAND_ISSUE_DURATION))
            + pos(metrics.getMetric(FrameMetrics.SWAP_BUFFERS_DURATION));

        boolean shouldFlush;
        boolean shouldSchedule = false;
        synchronized (metricsLock) {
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
            if (sync > maxSyncNs) maxSyncNs = sync;
            if (gpu > maxGpuNs) maxGpuNs = gpu;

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

            shouldFlush = count >= SAMPLE_CAP;
            if (!shouldFlush && !flushScheduled) {
                flushScheduled = true;
                shouldSchedule = true;
            }
        }

        if (shouldFlush) {
            flushOnMetricsThread();
        } else if (shouldSchedule) {
            Handler h = metricsHandler;
            if (h != null) h.postDelayed(flushTask, FLUSH_DELAY_MS);
        }
    }

    private void flushOnMetricsThread() {
        String payload;
        synchronized (metricsLock) {
            flushScheduled = false;
            if (count == 0) return;

            StringBuilder sb = new StringBuilder(128 + count * 8);
            sb.append(count).append(',')
                .append(jank).append(',')
                .append(lost).append(',')
                .append(hitchNs / 1_000L).append(',')
                .append(activeSpanNs / 1_000L).append(',')
                .append(activeIntervals).append(',')
                .append(maxTotalNs / 1_000L).append(',')
                .append(maxUiNs / 1_000L).append(',')
                .append(maxSyncNs / 1_000L).append(',')
                .append(maxGpuNs / 1_000L).append('|');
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
            maxSyncNs = 0;
            maxGpuNs = 0;
            payload = sb.toString();
        }
        post(() -> {
            OnFramesListener l = listener;
            if (l != null) l.onFrames(payload);
        });
    }
}
