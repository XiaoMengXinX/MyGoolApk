package com.lemonfish.mygoolapk;

import android.content.Context;
import android.graphics.Matrix;
import android.net.Uri;
import android.view.TextureView;

import androidx.media3.common.C;
import androidx.media3.common.MediaItem;
import androidx.media3.common.PlaybackException;
import androidx.media3.common.Player;
import androidx.media3.common.VideoSize;
import androidx.media3.exoplayer.ExoPlayer;

import java.io.File;

/**
 * Plays a file's picture once and never opens its audio track. A MediaPlayer at volume 0 still
 * counts as media playing, for which some systems and music apps pause the music.
 */
public final class SilentVideoView extends TextureView {
    public interface OnFirstFrameListener { void onFirstFrame(); }
    public interface OnEndListener { void onEnd(); }
    public interface OnPlaybackErrorListener { void onPlaybackError(String message); }

    private OnFirstFrameListener firstFrameListener;
    private OnEndListener endListener;
    private OnPlaybackErrorListener errorListener;
    private ExoPlayer player;
    private String path;
    private float aspect;

    public SilentVideoView(Context context) {
        super(context);
        setOpaque(false);
        setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_NO);
    }

    public void setOnFirstFrameListener(OnFirstFrameListener listener) { firstFrameListener = listener; }
    public void setOnEndListener(OnEndListener listener) { endListener = listener; }
    public void setOnPlaybackErrorListener(OnPlaybackErrorListener listener) { errorListener = listener; }

    public void setPath(String path) {
        if (path.equals(this.path)) return;
        this.path = path;
        release();
        if (isAttachedToWindow()) play();
    }

    @Override protected void onAttachedToWindow() {
        super.onAttachedToWindow();
        play();
    }

    @Override protected void onDetachedFromWindow() {
        release();
        super.onDetachedFromWindow();
    }

    @Override protected void onSizeChanged(int width, int height, int oldWidth, int oldHeight) {
        super.onSizeChanged(width, height, oldWidth, oldHeight);
        fit();
    }

    private void fit() {
        if (aspect <= 0 || getWidth() == 0 || getHeight() == 0) return;
        float view = (float) getWidth() / getHeight();
        Matrix contain = new Matrix();
        contain.setScale(Math.min(1, aspect / view), Math.min(1, view / aspect), getWidth() / 2f, getHeight() / 2f);
        setTransform(contain);
    }

    private void play() {
        if (path == null || player != null) return;
        player = new ExoPlayer.Builder(getContext()).build();
        player.setTrackSelectionParameters(player.getTrackSelectionParameters().buildUpon()
            .setTrackTypeDisabled(C.TRACK_TYPE_AUDIO, true).build());
        player.setVideoTextureView(this);
        player.addListener(new Player.Listener() {
            @Override public void onVideoSizeChanged(VideoSize size) {
                if (size.height == 0) return;
                aspect = size.width * size.pixelWidthHeightRatio / size.height;
                fit();
            }

            @Override public void onRenderedFirstFrame() {
                if (firstFrameListener != null) firstFrameListener.onFirstFrame();
            }

            @Override public void onPlaybackStateChanged(int state) {
                if (state == Player.STATE_ENDED && endListener != null) endListener.onEnd();
            }

            @Override public void onPlayerError(PlaybackException error) {
                if (errorListener != null) errorListener.onPlaybackError(error.getErrorCodeName());
            }
        });
        player.setMediaItem(MediaItem.fromUri(Uri.fromFile(new File(path))));
        player.prepare();
        player.play();
    }

    private void release() {
        if (player == null) return;
        player.release();
        player = null;
    }
}
