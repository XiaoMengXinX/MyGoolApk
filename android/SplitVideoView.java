package com.lemonfish.mygoolapk;

import android.content.Context;
import android.view.Gravity;
import android.view.TextureView;
import android.widget.FrameLayout;
import android.widget.MediaController;

import androidx.media3.common.AudioAttributes;
import androidx.media3.common.MediaItem;
import androidx.media3.common.PlaybackException;
import androidx.media3.common.Player;
import androidx.media3.common.VideoSize;
import androidx.media3.datasource.DefaultHttpDataSource;
import androidx.media3.exoplayer.ExoPlayer;
import androidx.media3.exoplayer.source.MergingMediaSource;
import androidx.media3.exoplayer.source.ProgressiveMediaSource;

import org.json.JSONObject;

import java.util.HashMap;
import java.util.Iterator;
import java.util.Map;

public final class SplitVideoView extends FrameLayout implements MediaController.MediaPlayerControl {
    public interface OnPlaybackErrorListener {
        void onPlaybackError(String message);
    }

    private final TextureView picture;
    private final MediaController controls;
    private ExoPlayer player;
    private OnPlaybackErrorListener listener;
    private String source;
    private float aspect;

    public SplitVideoView(Context context) {
        super(context);
        setBackgroundColor(0xff000000);
        picture = new TextureView(context);
        addView(picture, new LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT, Gravity.CENTER));
        controls = new MediaController(context, false);
        controls.setAnchorView(this);
        controls.setMediaPlayer(this);
        setContentDescription("视频播放控制");
        setOnClickListener(view -> {
            if (player == null) return;
            if (controls.isShowing()) controls.hide();
            else controls.show();
        });
    }

    public void setOnPlaybackErrorListener(OnPlaybackErrorListener listener) {
        this.listener = listener;
    }

    public void setSource(String source) {
        if (source.equals(this.source)) return;
        this.source = source;
        release();
        if (isAttachedToWindow()) prepare();
    }

    @Override protected void onAttachedToWindow() {
        super.onAttachedToWindow();
        prepare();
    }

    @Override protected void onDetachedFromWindow() {
        release();
        super.onDetachedFromWindow();
    }

    @Override protected void onWindowVisibilityChanged(int visibility) {
        super.onWindowVisibilityChanged(visibility);
        if (visibility != VISIBLE && controls != null) {
            controls.hide();
            pause();
        }
    }

    @Override protected void onSizeChanged(int width, int height, int oldWidth, int oldHeight) {
        super.onSizeChanged(width, height, oldWidth, oldHeight);
        fitPicture();
    }

    private void fitPicture() {
        if (aspect <= 0 || getWidth() == 0 || getHeight() == 0) return;
        LayoutParams frame = (LayoutParams) picture.getLayoutParams();
        int width = Math.min(getWidth(), Math.round(getHeight() * aspect));
        int height = Math.min(getHeight(), Math.round(getWidth() / aspect));
        if (width != frame.width || height != frame.height) {
            frame.width = width;
            frame.height = height;
            picture.setLayoutParams(frame);
        }
    }

    private void prepare() {
        if (source == null || player != null) return;
        try {
            JSONObject descriptor = new JSONObject(source);
            JSONObject requestHeaders = descriptor.optJSONObject("headers");
            Map<String, String> headers = new HashMap<>();
            if (requestHeaders != null) {
                for (Iterator<String> it = requestHeaders.keys(); it.hasNext();) {
                    String name = it.next();
                    headers.put(name, requestHeaders.getString(name));
                }
            }
            DefaultHttpDataSource.Factory http = new DefaultHttpDataSource.Factory()
                .setDefaultRequestProperties(headers);
            ProgressiveMediaSource.Factory tracks = new ProgressiveMediaSource.Factory(http);
            player = new ExoPlayer.Builder(getContext()).build();
            player.setAudioAttributes(AudioAttributes.DEFAULT, true);
            player.setVideoTextureView(picture);
            player.addListener(new Player.Listener() {
                private boolean prepared;

                @Override public void onPlaybackStateChanged(int state) {
                    if (state == Player.STATE_READY && !prepared) {
                        prepared = true;
                        // MediaController disables seeking if first shown before the timeline is ready.
                        controls.setEnabled(true);
                        player.play();
                        controls.show();
                    } else if (state == Player.STATE_ENDED && controls.isShowing()) {
                        controls.show();
                    }
                }

                @Override public void onVideoSizeChanged(VideoSize size) {
                    if (size.height > 0) {
                        aspect = size.width * size.pixelWidthHeightRatio / size.height;
                        fitPicture();
                    }
                }

                @Override public void onPlayerError(PlaybackException error) {
                    if (listener != null) listener.onPlaybackError(error.getErrorCodeName());
                }
            });
            player.setMediaSource(new MergingMediaSource(true, true,
                tracks.createMediaSource(MediaItem.fromUri(descriptor.getString("video"))),
                tracks.createMediaSource(MediaItem.fromUri(descriptor.getString("audio")))));
            player.prepare();
        } catch (org.json.JSONException error) {
            release();
            if (listener != null) listener.onPlaybackError("视频地址无效");
        }
    }

    private void release() {
        controls.hide();
        if (player != null) {
            player.release();
            player = null;
        }
    }

    @Override public void start() {
        if (player != null) {
            if (player.getPlaybackState() == Player.STATE_ENDED) player.seekToDefaultPosition();
            player.play();
        }
    }
    @Override public void pause() { if (player != null) player.pause(); }
    @Override public int getDuration() {
        return player == null ? 0 : (int) Math.max(0, player.getDuration());
    }
    @Override public int getCurrentPosition() { return player == null ? 0 : (int) player.getCurrentPosition(); }
    @Override public void seekTo(int position) { if (player != null) player.seekTo(position); }
    @Override public boolean isPlaying() {
        return player != null && player.getPlayWhenReady() && player.getPlaybackState() != Player.STATE_ENDED;
    }
    @Override public int getBufferPercentage() { return player == null ? 0 : player.getBufferedPercentage(); }
    @Override public boolean canPause() { return true; }
    @Override public boolean canSeekBackward() { return player != null && player.isCurrentMediaItemSeekable(); }
    @Override public boolean canSeekForward() { return canSeekBackward(); }
    @Override public int getAudioSessionId() { return player == null ? 0 : player.getAudioSessionId(); }
}
