package com.donggiagia.vviewwake;

import android.annotation.SuppressLint;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.net.ConnectivityManager;
import android.net.Network;
import android.net.wifi.WifiManager;
import android.os.Build;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.IBinder;
import android.os.PowerManager;
import android.util.Log;

import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.TimeUnit;

import okhttp3.OkHttpClient;
import okhttp3.Request;
import okhttp3.Response;
import okhttp3.WebSocket;
import okhttp3.WebSocketListener;
import okio.ByteString;

/** Stays connected to the VView servers and wakes machines when called. */
public final class WakeService extends Service {
    private static final String CHANNEL = "waiting";
    private static final long FIRST_WAIT = 2_000, LONGEST_WAIT = 60_000;
    /** When more packets go out after a call: one alone may get lost. */
    private static final long[] ROUNDS = {500, 1_500, 3_000, 6_000, 10_000};
    private static final int SEEN = 200;

    static final int IDLE = 0, CONNECTING = 1, READY = 2;
    /** For the window. */
    static volatile int status = IDLE;
    static volatile String lastName;
    static volatile long lastAt;

    private HandlerThread thread;
    private Handler work; // what follows is used on its thread only
    private OkHttpClient http;
    private final List<Line> lines = new ArrayList<>();
    private final Set<ByteString> seen = new LinkedHashSet<>(); // calls answered already
    private PowerManager.WakeLock awake;
    private WifiManager.WifiLock wifi;
    private ConnectivityManager.NetworkCallback watcher;

    /** Starts waiting, or takes a changed list of machines into account. */
    static void start(Context c) {
        Intent i = new Intent(c, WakeService.class);
        if (new Machines(c).all().isEmpty()) {
            c.stopService(i);
        } else if (Build.VERSION.SDK_INT >= 26) {
            c.startForegroundService(i);
        } else {
            c.startService(i);
        }
    }

    @Override
    public IBinder onBind(Intent i) {
        return null;
    }

    @Override
    @SuppressLint("WakelockTimeout") // the phone is plugged in and has nothing else to do
    @SuppressWarnings("deprecation") // the newer Wi-Fi mode only works with the screen on
    public void onCreate() {
        thread = new HandlerThread("wake");
        thread.start();
        work = new Handler(thread.getLooper());
        http = new OkHttpClient.Builder().pingInterval(30, TimeUnit.SECONDS).readTimeout(0, TimeUnit.SECONDS).build();
        awake = getSystemService(PowerManager.class).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "vview:wake");
        awake.acquire();
        wifi = ((WifiManager) getApplicationContext().getSystemService(WIFI_SERVICE))
                .createWifiLock(WifiManager.WIFI_MODE_FULL_HIGH_PERF, "vview:wake");
        wifi.acquire();
        watcher = new ConnectivityManager.NetworkCallback() {
            @Override
            public void onAvailable(Network n) {
                work.post(() -> {
                    for (Line l : lines) {
                        l.hurry();
                    }
                });
            }
        };
        getSystemService(ConnectivityManager.class).registerDefaultNetworkCallback(watcher);
    }

    @Override
    public int onStartCommand(Intent i, int flags, int id) {
        if (Build.VERSION.SDK_INT >= 29) {
            startForeground(1, notification(), ServiceInfo.FOREGROUND_SERVICE_TYPE_CONNECTED_DEVICE);
        } else {
            startForeground(1, notification());
        }
        work.post(this::reload);
        return START_STICKY;
    }

    @Override
    public void onDestroy() {
        getSystemService(ConnectivityManager.class).unregisterNetworkCallback(watcher);
        work.post(() -> {
            for (Line l : lines) {
                l.end();
            }
            lines.clear();
            status = IDLE;
            http.dispatcher().executorService().shutdown();
            thread.quitSafely();
        });
        wifi.release();
        awake.release();
    }

    @SuppressWarnings("deprecation") // the builder without a channel, before Android 8
    private Notification notification() {
        Notification.Builder b;
        if (Build.VERSION.SDK_INT >= 26) {
            NotificationChannel c = new NotificationChannel(CHANNEL, getString(R.string.channel), NotificationManager.IMPORTANCE_LOW);
            getSystemService(NotificationManager.class).createNotificationChannel(c);
            b = new Notification.Builder(this, CHANNEL);
        } else {
            b = new Notification.Builder(this);
        }
        return b.setSmallIcon(R.drawable.small)
                .setContentTitle(getString(R.string.app))
                .setContentText(getString(R.string.running))
                .setContentIntent(PendingIntent.getActivity(this, 0, new Intent(this, MainActivity.class), PendingIntent.FLAG_IMMUTABLE))
                .setOngoing(true)
                .build();
    }

    /** Connects anew, once per server. */
    private void reload() {
        for (Line l : lines) {
            l.end();
        }
        lines.clear();
        Map<String, List<Machine>> by = new LinkedHashMap<>();
        for (Machine m : new Machines(this).all()) {
            by.computeIfAbsent(m.server, s -> new ArrayList<>()).add(m);
        }
        for (Map.Entry<String, List<Machine>> e : by.entrySet()) {
            lines.add(new Line(e.getKey(), e.getValue()));
        }
        show();
        for (Line l : lines) {
            l.connect();
        }
    }

    private void show() {
        int s = lines.isEmpty() ? IDLE : READY;
        for (Line l : lines) {
            if (!l.open) {
                s = CONNECTING;
            }
        }
        status = s;
    }

    /** The connection to one server. */
    private final class Line extends WebSocketListener {
        final String server;
        final Map<String, Machine> machines = new LinkedHashMap<>(); // by topic
        final Runnable again = this::connect;
        WebSocket ws; // null while waiting to connect
        boolean open, over;
        long wait = FIRST_WAIT;

        Line(String server, List<Machine> list) {
            this.server = server;
            for (Machine m : list) {
                machines.put(m.topic(), m);
            }
        }

        void connect() {
            if (!over && ws == null) {
                ws = http.newWebSocket(new Request.Builder().url(server).build(), this);
            }
        }

        /** There is a network again, so waiting is pointless. */
        void hurry() {
            if (ws == null) {
                wait = FIRST_WAIT;
                work.removeCallbacks(again);
                connect();
            }
        }

        void end() {
            over = true;
            work.removeCallbacks(again);
            if (ws != null) {
                ws.cancel();
            }
        }

        private void lost(WebSocket from, String why) {
            work.post(() -> {
                if (over || from != ws) {
                    return;
                }
                Log.i("vview", server + ": " + why);
                ws = null;
                open = false;
                show();
                work.postDelayed(again, wait);
                wait = Math.min(wait * 2, LONGEST_WAIT);
            });
        }

        @Override
        public void onOpen(WebSocket from, Response r) {
            from.send(json("t", "watch", "topics", String.join(" ", machines.keySet())));
            work.post(() -> {
                if (from != ws || over) {
                    return;
                }
                open = true;
                show();
                // Refused, it would be closed at once; only then does it count.
                work.postDelayed(() -> {
                    if (from == ws) {
                        wait = FIRST_WAIT;
                    }
                }, 10_000);
            });
        }

        @Override
        public void onMessage(WebSocket from, String text) {
            work.post(() -> {
                if (from == ws && !over) {
                    heard(text);
                }
            });
        }

        @Override
        public void onClosing(WebSocket from, int code, String reason) {
            from.close(1000, null);
            lost(from, "closed: " + reason);
        }

        @Override
        public void onFailure(WebSocket from, Throwable t, Response r) {
            lost(from, String.valueOf(t));
        }

        private void heard(String text) {
            String sid;
            Machine m;
            ByteString call;
            try {
                JSONObject o = new JSONObject(text);
                if (!"wake".equals(o.optString("t"))) {
                    return;
                }
                sid = o.getString("sid");
                m = machines.get(o.getString("topic"));
                call = ByteString.decodeBase64(o.getString("data"));
            } catch (JSONException e) {
                return;
            }
            if (m == null || call == null) {
                return;
            }
            switch (m.check(call.toByteArray(), System.currentTimeMillis())) {
                case FALSE:
                    return;
                case CLOCK:
                    ws.send(json("t", "woke", "sid", sid, "err", "clock"));
                    return;
                default:
            }
            if (!seen.add(call)) {
                return; // someone plays an old call again
            }
            if (seen.size() > SEEN) {
                seen.remove(seen.iterator().next());
            }
            boolean sent = Caller.call(WakeService.this, m);
            for (long after : ROUNDS) {
                work.postDelayed(() -> Caller.call(WakeService.this, m), after);
            }
            if (sent) {
                lastName = m.name;
                lastAt = System.currentTimeMillis();
                ws.send(json("t", "woke", "sid", sid));
            } else {
                ws.send(json("t", "woke", "sid", sid, "err", "net"));
            }
        }
    }

    private static String json(String... kv) {
        JSONObject o = new JSONObject();
        try {
            for (int i = 0; i < kv.length; i += 2) {
                o.put(kv[i], kv[i + 1]);
            }
        } catch (JSONException e) {
            throw new IllegalStateException(e);
        }
        return o.toString();
    }
}
