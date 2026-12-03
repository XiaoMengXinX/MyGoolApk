package com.lemonfish.mygoolapk;

import android.app.Activity;
import android.content.Context;
import android.content.ContextWrapper;
import android.content.pm.ActivityInfo;
import android.graphics.Bitmap;
import android.graphics.ImageDecoder;
import android.os.Build;
import android.view.Window;
import android.widget.ImageView;

import java.io.File;
import java.io.IOException;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;

public final class HDRPhotoView extends ImageView {
    public interface OnDecodedListener {
        void onDecoded(boolean ok);
    }

    private static final ExecutorService DECODER = Executors.newSingleThreadExecutor();
    // Android's recording canvas rejects bitmaps over 100 MiB. Allow for FP16.
    private static final int MAX_PIXELS = 100 * 1024 * 1024 / 8;

    private String path;
    private Future<?> pending;
    private int request;
    private Window hdrWindow;
    private int previousColorMode;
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
        this.path = path;
        clearImage();
        if (isAttachedToWindow()) loadImage();
    }

    @Override protected void onAttachedToWindow() {
        super.onAttachedToWindow();
        loadImage();
    }

    @Override protected void onDetachedFromWindow() {
        clearImage();
        super.onDetachedFromWindow();
    }

    private void clearImage() {
        request++;
        if (pending != null) {
            pending.cancel(true);
            pending = null;
        }
        setImageDrawable(null);
        if (hdrWindow != null) {
            hdrWindow.setColorMode(previousColorMode);
            hdrWindow = null;
        }
    }

    private void loadImage() {
        if (path == null || path.isEmpty()) return;
        File file = new File(path);
        int id = request;
        pending = DECODER.submit(() -> {
            Bitmap bitmap;
            try {
                bitmap = ImageDecoder.decodeBitmap(ImageDecoder.createSource(file), (decoder, info, source) -> {
                    int width = info.getSize().getWidth();
                    int height = info.getSize().getHeight();
                    double pixels = (double) width * height;
                    if (pixels > MAX_PIXELS) {
                        double scale = Math.sqrt(MAX_PIXELS / pixels);
                        decoder.setTargetSize(Math.max(1, (int) (width * scale)), Math.max(1, (int) (height * scale)));
                    }
                });
            } catch (IOException | IllegalArgumentException e) {
                bitmap = null;
            }
            Bitmap result = bitmap;
            post(() -> {
                if (id != request) return;
                pending = null;
                if (result != null) {
                    setImageBitmap(result);
                    if (Build.VERSION.SDK_INT >= 34 && result.hasGainmap()) enableHDR();
                }
                if (listener != null) listener.onDecoded(result != null);
            });
        });
    }

    private void enableHDR() {
        Context context = getContext();
        while (context instanceof ContextWrapper && !(context instanceof Activity)) {
            context = ((ContextWrapper) context).getBaseContext();
        }
        if (context instanceof Activity) {
            hdrWindow = ((Activity) context).getWindow();
            previousColorMode = hdrWindow.getColorMode();
            hdrWindow.setColorMode(ActivityInfo.COLOR_MODE_HDR);
        }
    }
}
