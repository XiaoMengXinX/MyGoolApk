package com.lemonfish.mygoolapk;

import android.content.Context;
import android.graphics.Matrix;
import android.graphics.SurfaceTexture;
import android.hardware.Camera;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.Looper;
import android.os.SystemClock;
import android.view.Surface;
import android.view.TextureView;

import com.google.zxing.BinaryBitmap;
import com.google.zxing.DecodeHintType;
import com.google.zxing.PlanarYUVLuminanceSource;
import com.google.zxing.ReaderException;
import com.google.zxing.common.HybridBinarizer;
import com.google.zxing.qrcode.QRCodeReader;

import java.io.IOException;
import java.util.Collections;
import java.util.List;

@SuppressWarnings("deprecation")
public final class DraftCameraView extends TextureView implements TextureView.SurfaceTextureListener {
    public interface OnCodeListener { void onCode(String code); }
    public interface OnCameraErrorListener { void onCameraError(); }
    public interface OnTorchAvailableListener { void onTorchAvailable(boolean available); }

    private OnCodeListener codeListener;
    private OnCameraErrorListener errorListener;
    private OnTorchAvailableListener torchListener;
    private static final class CameraWorker {
        static final Handler handler;
        static {
            HandlerThread thread = new HandlerThread("draft-camera");
            thread.start();
            handler = new Handler(thread.getLooper());
        }
    }

    private static final class Capture {
        final SurfaceTexture texture;
        Camera camera;
        boolean stopping;
        boolean releaseTexture;
        Capture(SurfaceTexture texture) { this.texture = texture; }
    }

    private final Handler main = new Handler(Looper.getMainLooper());
    private Capture capture;
    private boolean torch;
    private boolean active;
    private volatile int generation;
    private int previewWidth, previewHeight;

    public DraftCameraView(Context context) {
        super(context);
        setSurfaceTextureListener(this);
        setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_NO);
    }

    public void setOnCodeListener(OnCodeListener listener) { codeListener = listener; }
    public void setOnCameraErrorListener(OnCameraErrorListener listener) { errorListener = listener; }
    public void setOnTorchAvailableListener(OnTorchAvailableListener listener) { torchListener = listener; }

    public void setActive(boolean value) {
        if (active == value) return;
        active = value;
        if (active) start();
        else stop();
    }

    public void setTorch(boolean enabled) {
        torch = enabled;
        Capture current = capture;
        if (current != null && !current.stopping) {
            CameraWorker.handler.post(() -> updateTorch(current.camera, enabled));
        }
    }

    @Override public void onSurfaceTextureAvailable(SurfaceTexture texture, int width, int height) { start(); }
    @Override public void onSurfaceTextureSizeChanged(SurfaceTexture texture, int width, int height) { fitPreview(); }
    @Override public void onSurfaceTextureUpdated(SurfaceTexture texture) {}
    @Override public boolean onSurfaceTextureDestroyed(SurfaceTexture texture) {
        // The worker releases the camera before releasing the texture it writes to.
        if (capture == null || capture.texture != texture) return true;
        capture.releaseTexture = true;
        stop();
        return false;
    }
    @Override protected void onDetachedFromWindow() {
        stop();
        super.onDetachedFromWindow();
    }

    private void start() {
        if (!active || !isAttachedToWindow() || !isAvailable() || capture != null) return;
        Capture current = new Capture(getSurfaceTexture());
        capture = current;
        int run = ++generation;
        int rotation = getDisplay().getRotation();
        boolean enableTorch = torch;
        CameraWorker.handler.post(() -> open(current, rotation, run, enableTorch));
    }

    private void open(Capture current, int rotation, int run, boolean enableTorch) {
        if (run != generation) return;
        try {
            Camera.CameraInfo info = new Camera.CameraInfo();
            int id = 0;
            for (; id < Camera.getNumberOfCameras(); id++) {
                Camera.getCameraInfo(id, info);
                if (info.facing == Camera.CameraInfo.CAMERA_FACING_BACK) break;
            }
            Camera camera = current.camera = Camera.open(id);
            int degrees = rotation == Surface.ROTATION_90 ? 90 : rotation == Surface.ROTATION_180 ? 180 :
                rotation == Surface.ROTATION_270 ? 270 : 0;
            int direction = (info.orientation - degrees + 360) % 360;
            camera.setDisplayOrientation(direction);
            Camera.Parameters params = camera.getParameters();
            List<String> focusModes = params.getSupportedFocusModes();
            if (focusModes != null && focusModes.contains(Camera.Parameters.FOCUS_MODE_CONTINUOUS_PICTURE)) {
                params.setFocusMode(Camera.Parameters.FOCUS_MODE_CONTINUOUS_PICTURE);
            }
            Camera.Size size = params.getPreviewSize();
            for (Camera.Size candidate : params.getSupportedPreviewSizes()) {
                if (Math.max(candidate.width, candidate.height) <= 1280 &&
                    (Math.max(size.width, size.height) > 1280 || candidate.width * candidate.height > size.width * size.height)) {
                    size = candidate;
                }
            }
            params.setPreviewSize(size.width, size.height);
            camera.setParameters(params);
            final int width = size.width, height = size.height;
            final boolean sideways = direction % 180 != 0;
            final boolean hasTorch = params.getSupportedFlashModes() != null &&
                params.getSupportedFlashModes().contains(Camera.Parameters.FLASH_MODE_TORCH);
            if (hasTorch) updateTorch(camera, enableTorch);
            post(() -> {
                if (run != generation) return;
                previewWidth = sideways ? height : width;
                previewHeight = sideways ? width : height;
                fitPreview();
                if (torchListener != null) torchListener.onTorchAvailable(hasTorch);
            });
            camera.setPreviewTexture(current.texture);
            QRCodeReader decoder = new QRCodeReader();
            final long[] last = {0};
            camera.setPreviewCallback((data, source) -> {
                long now = SystemClock.uptimeMillis();
                if (run != generation || now - last[0] < 200) return;
                last[0] = now;
                try {
                    PlanarYUVLuminanceSource image = new PlanarYUVLuminanceSource(data, width, height, 0, 0, width, height, false);
                    String code = decoder.decode(new BinaryBitmap(new HybridBinarizer(image)),
                        Collections.singletonMap(DecodeHintType.TRY_HARDER, Boolean.TRUE)).getText();
                    post(() -> { if (run == generation && codeListener != null) codeListener.onCode(code); });
                } catch (ReaderException ignored) {
                    // Most camera frames contain no code.
                }
            });
            camera.startPreview();
        } catch (RuntimeException | IOException e) {
            release(current);
            post(() -> { if (run == generation && errorListener != null) errorListener.onCameraError(); });
        }
    }

    private void fitPreview() {
        float width = getWidth(), height = getHeight();
        if (width == 0 || height == 0 || previewWidth == 0 || previewHeight == 0) return;
        float scale = Math.max(width / previewWidth, height / previewHeight);
        Matrix transform = new Matrix();
        transform.setScale(previewWidth * scale / width, previewHeight * scale / height, width / 2, height / 2);
        setTransform(transform);
    }

    private void updateTorch(Camera camera, boolean enabled) {
        if (camera == null) return;
        try {
            Camera.Parameters params = camera.getParameters();
            if (params.getSupportedFlashModes() == null ||
                !params.getSupportedFlashModes().contains(Camera.Parameters.FLASH_MODE_TORCH)) return;
            params.setFlashMode(enabled ? Camera.Parameters.FLASH_MODE_TORCH : Camera.Parameters.FLASH_MODE_OFF);
            camera.setParameters(params);
        } catch (RuntimeException ignored) {
            // The camera can become unavailable while switching apps.
        }
    }

    private void stop() {
        Capture current = capture;
        if (current == null || current.stopping) return;
        current.stopping = true;
        ++generation;
        CameraWorker.handler.post(() -> {
            release(current);
            main.post(() -> {
                if (current.releaseTexture) current.texture.release();
                capture = null;
                start();
            });
        });
    }

    private static void release(Capture current) {
        Camera camera = current.camera;
        current.camera = null;
        if (camera != null) {
            camera.setPreviewCallback(null);
            camera.release();
        }
    }
}
