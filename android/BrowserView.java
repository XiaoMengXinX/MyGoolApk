package com.lemonfish.mygoolapk;

import android.content.ActivityNotFoundException;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import android.view.View;

public final class BrowserView extends View {
    public interface OnOpenFailedListener { void onOpenFailed(); }
    private OnOpenFailedListener listener;

    public BrowserView(Context context) { super(context); }
    public void setOnOpenFailedListener(OnOpenFailedListener listener) { this.listener = listener; }

    public void openURL(String address) {
        Intent web = new Intent(Intent.ACTION_VIEW, Uri.parse(address));
        // Restrict resolution to browsers even if this host has a verified App Link.
        web.setSelector(new Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_APP_BROWSER));
        web.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        try {
            getContext().startActivity(web);
        } catch (ActivityNotFoundException | SecurityException e) {
            if (listener != null) listener.onOpenFailed();
        }
    }
}
