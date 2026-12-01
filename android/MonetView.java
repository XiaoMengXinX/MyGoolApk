package com.lemonfish.mygoolapk;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.res.Configuration;
import android.content.res.Resources;
import android.os.Build;
import android.view.View;

public final class MonetView extends View {
    public interface OnPaletteListener {
        void onPalette(String colors);
    }

    private static final String[] PALETTES = {
        "accent1", "accent2", "accent3", "neutral1", "neutral2"
    };
    private static final int[] SHADES = {0, 10, 50, 100, 200, 300, 400, 500, 600, 700, 800, 900, 1000};

    private OnPaletteListener listener;
    private String previous = "";
    private final BroadcastReceiver wallpaper = new BroadcastReceiver() {
        @Override public void onReceive(Context context, Intent intent) {
            publishPalette();
        }
    };

    public MonetView(Context context) {
        super(context);
        setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_NO);
    }

    public void setOnPaletteListener(OnPaletteListener listener) {
        this.listener = listener;
        previous = "";
        publishPalette();
    }

    @Override protected void onAttachedToWindow() {
        super.onAttachedToWindow();
        if (Build.VERSION.SDK_INT >= 31) {
            IntentFilter filter = new IntentFilter(Intent.ACTION_WALLPAPER_CHANGED);
            if (Build.VERSION.SDK_INT >= 33) {
                getContext().registerReceiver(wallpaper, filter, Context.RECEIVER_EXPORTED);
            } else {
                getContext().registerReceiver(wallpaper, filter);
            }
            publishPalette();
        }
    }

    @Override protected void onDetachedFromWindow() {
        if (Build.VERSION.SDK_INT >= 31) {
            getContext().unregisterReceiver(wallpaper);
        }
        super.onDetachedFromWindow();
    }

    @Override protected void onConfigurationChanged(Configuration configuration) {
        super.onConfigurationChanged(configuration);
        publishPalette();
    }

    @Override public void onWindowFocusChanged(boolean focused) {
        super.onWindowFocusChanged(focused);
        if (focused) publishPalette();
    }

    private void publishPalette() {
        if (Build.VERSION.SDK_INT < 31 || listener == null) return;

        Resources resources = getResources();
        StringBuilder colors = new StringBuilder();
        for (String palette : PALETTES) {
            for (int shade : SHADES) {
                int id = resources.getIdentifier("system_" + palette + "_" + shade, "color", "android");
                if (id == 0) return;
                if (colors.length() != 0) colors.append(',');
                colors.append(Integer.toHexString(resources.getColor(id, null) & 0xffffff));
            }
        }
        String value = colors.toString();
        if (value.equals(previous)) return;
        previous = value;
        listener.onPalette(value);
    }
}
