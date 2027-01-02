package com.github.catvod.spider;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.Context;
import android.os.Handler;
import android.os.Looper;
import com.github.catvod.crawler.Spider;
import java.io.ByteArrayInputStream;
import java.lang.reflect.Field;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.CountDownLatch;

/** Also compiled with D8 for the Android TV smoke test. */
public class LocalFixture extends Spider {
    private int count;
    private static boolean asked;
    @Override public void init(Context context, String ext) throws Exception {
        if (ext.equals("native")) throw new UnsatisfiedLinkError();
        if (ext.equals("signature")) throw new SecurityException();
        if (ext.equals("missing")) throw new NoClassDefFoundError();
        super.init(context, ext);
    }
    @Override public String homeContent(boolean filter) {
        return result(extend + "-" + (++count));
    }
    @Override public String categoryContent(String tid, String pg, boolean filter, HashMap<String, String> extend) {
        return result(tid + pg + extend.get("year"));
    }
    @Override public String searchContent(String key, boolean quick) throws Exception {
        if (key.equals("throw")) throw new LinkageError();
        if (key.equals("wait")) Thread.sleep(30000);
        if (key.equals("window")) ((Activity) null).getWindow();
        if (key.startsWith("dialog")) {
            Thread shown = new Thread(() -> {});
            new Handler(Looper.getMainLooper()).post(() -> {
                try { new AlertDialog.Builder(null); } finally { shown.start(); }
            });
            while (shown.getState() == Thread.State.NEW) Thread.sleep(5);
            Thread.sleep(50);
            return key.equals("dialog") ? "" : result(key);
        }
        return result(key);
    }
    @Override public String detailContent(List<String> ids) { return result(ids.get(0)); }
    /** As the plugins' Init.getActivity() does it. */
    private static Activity getActivity() throws Exception {
        Class<?> thread = Class.forName("android.app.ActivityThread");
        Field activities = thread.getDeclaredField("mActivities");
        activities.setAccessible(true);
        for (Object record : ((Map<?, ?>) activities.get(thread.getMethod("currentActivityThread").invoke(null))).values()) {
            Field paused = record.getClass().getDeclaredField("paused");
            paused.setAccessible(true);
            if (paused.getBoolean(record)) continue;
            Field activity = record.getClass().getDeclaredField("activity");
            activity.setAccessible(true);
            return (Activity) activity.get(record);
        }
        return null;
    }
    /** A netdisk's: its code comes up once, on the main thread, and nothing tells when it could not. */
    private String scan(String id) throws Exception {
        CountDownLatch over = new CountDownLatch(1);
        boolean[] scanned = {false};
        if (!asked) {
            asked = true;
            new Handler(Looper.getMainLooper()).post(() -> {
                try {
                    Activity activity = getActivity();
                    activity.getWindow().getDecorView();
                    new AlertDialog.Builder(activity).setTitle("code")
                        .setPositiveButton("scanned", (dialog, which) -> scanned[0] = true)
                        .setOnDismissListener(dialog -> over.countDown()).show();
                } catch (Exception e) { over.countDown(); }
            });
            over.await();
        }
        return scanned[0] ? "{\"url\":\"https://example.org/" + id + ".mp4\"}" : "{\"url\":\"\",\"msg\":\"未扫码登录无法观看\"}";
    }
    @Override public String playerContent(String flag, String id, List<String> flags) throws Exception {
        if (extend.equals("scan")) return scan(id);
        if (extend.equals("proxy")) return "{\"url\":\"proxy:\\/\\/do=play&id=" + id + "\"}";
        if (extend.equals("getUrl")) return "{\"url\":[\"HD\",\"" + Proxy.getUrl() + "?do=play&id=" + id + "\"]}";
        return "{\"url\":\"https://example.org/" + id + ".mp4\",\"parse\":0}";
    }
    @Override public Object[] proxyLocal(Map<String, String> params) {
        String body = extend + ":" + params.get("do") + ":" + params.get("id") + ":" + params.get("range");
        Map<String, String> headers = new HashMap<>();
        headers.put("Accept-Ranges", "bytes");
        return new Object[]{206, "video/mp4", new ByteArrayInputStream(body.getBytes()), headers};
    }
    private String result(String title) {
        return "{\"list\":[{\"vod_id\":\"42\",\"vod_name\":\"" + title + "\",\"vod_play_from\":\"DEX\",\"vod_play_url\":\"Play$42\"}]}";
    }
}
