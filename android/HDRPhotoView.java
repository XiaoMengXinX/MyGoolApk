package com.lemonfish.mygoolapk;

import android.app.Activity;
import android.content.Context;
import android.content.ContextWrapper;
import android.content.pm.ActivityInfo;
import android.graphics.Bitmap;
import android.graphics.ImageDecoder;
import android.os.Build;
import android.os.SystemClock;
import android.view.Window;
import android.widget.ImageView;

import java.io.File;
import java.io.IOException;
import java.util.Objects;
import java.util.WeakHashMap;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;

public final class HDRPhotoView extends ImageView {
    public interface OnDecodedListener {
        void onDecoded(boolean ok, boolean gainMap, int width, int height, double millis);
    }

    private static final ExecutorService DECODER = Executors.newSingleThreadExecutor();
    // Adjacent pages can be decoded at the same time in one window.
    private static final WeakHashMap<Window, WindowMode> HDR_WINDOWS = new WeakHashMap<>();
    // Android's recording canvas rejects bitmaps over 100 MiB. Allow for FP16.
    private static final int MAX_PIXELS = 100 * 1024 * 1024 / 8;

    private static final class WindowMode {
        final int previous;
        int users;

        WindowMode(int previous) {
            this.previous = previous;
        }
    }

    private String path;
    private Future<?> pending;
    private int request;
    private Window hdrWindow;
    private boolean fullResolution;
    private boolean decodedAtFullSize;
    private OnDecodedListener listener;

    public HDRPhotoView(Context context) {
        super(context);
        setScaleType(ScaleType.FIT_CENTER);
        setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_NO);
    }

    public void setOnDecodedListener(OnDecodedListener listener) {
        this.listener = listener;
    }

    public void setPath(String path) {
        if (Objects.equals(this.path, path)) return;
        this.path = path;
        clearImage();
        loadImage();
    }

    public void setFullResolution(boolean zoomed) {
        if (!zoomed || fullResolution) return;
        fullResolution = true;
        loadImage();
    }

    @Override protected void onAttachedToWindow() {
        super.onAttachedToWindow();
        loadImage();
    }

    @Override protected void onDetachedFromWindow() {
        clearImage();
        super.onDetachedFromWindow();
    }

    @Override protected void onSizeChanged(int w, int h, int oldw, int oldh) {
        super.onSizeChanged(w, h, oldw, oldh);
        if (!fullResolution || oldw == 0 || oldh == 0) loadImage();
    }

    private void cancelDecode() {
        request++;
        if (pending != null) {
            pending.cancel(true);
            pending = null;
        }
    }

    private void clearImage() {
        cancelDecode();
        decodedAtFullSize = false;
        setImageDrawable(null);
        disableHDR();
    }

    private void loadImage() {
        int viewWidth = getWidth(), viewHeight = getHeight();
        if (!isAttachedToWindow() || path == null || path.isEmpty() || viewWidth <= 0 || viewHeight <= 0
                || decodedAtFullSize) return;
        cancelDecode();
        File file = new File(path);
        boolean full = fullResolution;
        int id = request;
        pending = DECODER.submit(() -> {
            long start = SystemClock.elapsedRealtimeNanos();
            boolean[] atFullSize = {false};
            Bitmap bitmap;
            try {
                bitmap = ImageDecoder.decodeBitmap(ImageDecoder.createSource(file), (decoder, info, source) -> {
                    int width = info.getSize().getWidth();
                    int height = info.getSize().getHeight();
                    double cap = Math.min(1, Math.sqrt(MAX_PIXELS / ((double) width * height)));
                    double scale = full ? cap : Math.min(cap, Math.min((double) viewWidth / width, (double) viewHeight / height));
                    atFullSize[0] = scale == cap;
                    if (scale < 1) {
                        decoder.setTargetSize(Math.max(1, (int) (width * scale)), Math.max(1, (int) (height * scale)));
                    }
                });
                bitmap.prepareToDraw();
            } catch (IOException | IllegalArgumentException e) {
                bitmap = null;
            }
            Bitmap result = bitmap;
            boolean gainMap = result != null && Build.VERSION.SDK_INT >= 34 && result.hasGainmap();
            double millis = (SystemClock.elapsedRealtimeNanos() - start) / 1_000_000.0;
            post(() -> {
                if (id != request) return;
                pending = null;
                if (result != null) {
                    decodedAtFullSize = atFullSize[0];
                    setImageBitmap(result);
                    if (gainMap) enableHDR();
                    else disableHDR();
                }
                if (listener != null) {
                    listener.onDecoded(result != null, gainMap,
                            result == null ? 0 : result.getWidth(), result == null ? 0 : result.getHeight(), millis);
                }
            });
        });
    }

    private void enableHDR() {
        if (hdrWindow != null) return;
        Context context = getContext();
        while (context instanceof ContextWrapper && !(context instanceof Activity)) {
            context = ((ContextWrapper) context).getBaseContext();
        }
        if (context instanceof Activity) {
            hdrWindow = ((Activity) context).getWindow();
            WindowMode mode = HDR_WINDOWS.get(hdrWindow);
            if (mode == null) {
                mode = new WindowMode(hdrWindow.getColorMode());
                HDR_WINDOWS.put(hdrWindow, mode);
                hdrWindow.setColorMode(ActivityInfo.COLOR_MODE_HDR);
            }
            mode.users++;
        }
    }

    private void disableHDR() {
        if (hdrWindow == null) return;
        WindowMode mode = HDR_WINDOWS.get(hdrWindow);
        if (--mode.users == 0) {
            hdrWindow.setColorMode(mode.previous);
            HDR_WINDOWS.remove(hdrWindow);
        }
        hdrWindow = null;
    }
}
