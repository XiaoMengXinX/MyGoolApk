package com.lemonfish.mygoolapk;

import android.app.ActivityManager;
import android.app.ApplicationExitInfo;
import android.content.Context;
import android.content.pm.PackageManager;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.view.View;

import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.util.List;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

// ExitInfoView reports how the app's earlier processes ended, as Android 11
// and later record it, with the trace of a native crash (Android 12 and
// later) or of an ANR copied to a file. A process that stopped responding and
// was ended some other way, as by a force stop, keeps its ANR's trace.
public final class ExitInfoView extends View {
    public interface OnExitsListener {
        void onExits(String exits);
    }

    private OnExitsListener listener;

    public ExitInfoView(Context context) {
        super(context);
        setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_NO);
    }

    public void setOnExitsListener(OnExitsListener listener) {
        this.listener = listener;
    }

    // request is the time in milliseconds to report exits after, and the
    // directory for the traces on the next line. NSGo sets the listener first.
    public void setRequest(String request) {
        if (Build.VERSION.SDK_INT < 30) {
            return;
        }
        int split = request.indexOf('\n');
        long after = Long.parseLong(request.substring(0, split));
        File directory = new File(request.substring(split + 1));
        Context app = getContext().getApplicationContext();
        Handler main = new Handler(Looper.getMainLooper());
        new Thread(() -> {
            String exits = Records.read(app, after, directory);
            main.post(() -> listener.onExits(exits));
        }, "exit-info").start();
    }

    // Records keeps ApplicationExitInfo out of the view's own methods: NSGo
    // lists those by reflection, which fails where the class is missing.
    private static final class Records {
        static String read(Context context, long after, File directory) {
            JSONArray out = new JSONArray();
            try {
                long updated = context.getPackageManager().getPackageInfo(context.getPackageName(), 0).lastUpdateTime;
                List<ApplicationExitInfo> infos = context.getSystemService(ActivityManager.class)
                        .getHistoricalProcessExitReasons(null, 0, 0);
                for (ApplicationExitInfo info : infos) {
                    if (info.getTimestamp() <= after || !context.getPackageName().equals(info.getProcessName())) {
                        continue;
                    }
                    JSONObject exit = new JSONObject()
                            .put("time", info.getTimestamp())
                            .put("reason", info.getReason())
                            .put("status", info.getStatus())
                            .put("importance", info.getImportance())
                            .put("pss", info.getPss())
                            .put("rss", info.getRss())
                            .put("older", info.getTimestamp() < updated);
                    if (info.getDescription() != null) {
                        exit.put("description", info.getDescription());
                    }
                    exit.put("trace", copyTrace(info, directory));
                    out.put(exit);
                }
            } catch (JSONException | PackageManager.NameNotFoundException e) {
                throw new AssertionError(e);
            }
            return out.toString();
        }

        // copyTrace returns the file's path, or "" when the system kept no trace.
        private static String copyTrace(ApplicationExitInfo info, File directory) {
            File file = null;
            try (InputStream in = info.getTraceInputStream()) {
                if (in == null) {
                    return "";
                }
                file = File.createTempFile("exit-", ".trace", directory);
                try (OutputStream out = new FileOutputStream(file)) {
                    byte[] buffer = new byte[65536];
                    for (int n; (n = in.read(buffer)) > 0; ) {
                        out.write(buffer, 0, n);
                    }
                }
                return file.getPath();
            } catch (IOException e) {
                if (file != null) {
                    file.delete();
                }
                return "";
            }
        }
    }
}
