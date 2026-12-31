package com.donggiagia.vviewwake;

import android.Manifest;
import android.annotation.SuppressLint;
import android.app.Activity;
import android.app.AlertDialog;
import android.content.ActivityNotFoundException;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.os.PowerManager;
import android.provider.Settings;
import android.view.View;
import android.view.ViewGroup;
import android.widget.TextView;
import android.widget.Toast;

import com.google.zxing.integration.android.IntentIntegrator;
import com.google.zxing.integration.android.IntentResult;

import java.text.DateFormat;
import java.util.Date;
import java.util.List;

/** The only window: which computers there are, and whether all is well. */
public final class MainActivity extends Activity {
    private final Handler ui = new Handler(Looper.getMainLooper());
    private final Runnable tick = this::refresh;
    private Machines machines;

    @Override
    protected void onCreate(Bundle b) {
        super.onCreate(b);
        machines = new Machines(this);
        setContentView(R.layout.main);
        findViewById(R.id.scan).setOnClickListener(v -> new IntentIntegrator(this)
                .setDesiredBarcodeFormats(IntentIntegrator.QR_CODE)
                .setPrompt(getString(R.string.aim))
                .setBeepEnabled(false)
                .setOrientationLocked(false)
                .initiateScan());
        findViewById(R.id.battery).setOnClickListener(v -> askBattery());
        if (Build.VERSION.SDK_INT >= 33
                && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
            requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, 1);
        }
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (WakeService.status == WakeService.IDLE) {
            WakeService.start(this);
        }
        list();
        refresh();
    }

    @Override
    protected void onPause() {
        super.onPause();
        ui.removeCallbacks(tick);
    }

    @SuppressLint("BatteryLife") // waiting for calls is all this app does
    private void askBattery() {
        try {
            startActivity(new Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:" + getPackageName())));
        } catch (ActivityNotFoundException e) {
            startActivity(new Intent(Settings.ACTION_SETTINGS));
        }
    }

    @Override
    @SuppressWarnings("deprecation") // the newer way needs libraries this app can do without
    protected void onActivityResult(int request, int result, Intent data) {
        IntentResult r = IntentIntegrator.parseActivityResult(request, result, data);
        if (r == null || r.getContents() == null) {
            return;
        }
        try {
            Machine m = Machine.parse(r.getContents());
            machines.add(m);
            WakeService.start(this);
            list();
            Toast.makeText(this, getString(R.string.added, m.name), Toast.LENGTH_LONG).show();
        } catch (IllegalArgumentException e) {
            Toast.makeText(this, R.string.wrong_code, Toast.LENGTH_LONG).show();
        }
    }

    private void refresh() {
        ui.removeCallbacks(tick);
        TextView status = findViewById(R.id.status);
        int s = WakeService.status;
        status.setText(s == WakeService.READY ? R.string.ready : s == WakeService.CONNECTING ? R.string.connecting : R.string.none);
        TextView last = findViewById(R.id.last);
        String name = WakeService.lastName;
        last.setVisibility(name == null ? View.GONE : View.VISIBLE);
        if (name != null) {
            last.setText(getString(R.string.last, name,
                    DateFormat.getDateTimeInstance(DateFormat.SHORT, DateFormat.SHORT).format(new Date(WakeService.lastAt))));
        }
        boolean free = getSystemService(PowerManager.class).isIgnoringBatteryOptimizations(getPackageName());
        findViewById(R.id.saving).setVisibility(free ? View.GONE : View.VISIBLE);
        ui.postDelayed(tick, 1000);
    }

    private void list() {
        ViewGroup box = findViewById(R.id.machines);
        box.removeAllViews();
        List<Machine> all = machines.all();
        for (Machine m : all) {
            View row = getLayoutInflater().inflate(R.layout.machine, box, false);
            ((TextView) row.findViewById(R.id.name)).setText(m.name);
            row.findViewById(R.id.call).setOnClickListener(v -> call(m));
            row.findViewById(R.id.remove).setOnClickListener(v -> new AlertDialog.Builder(this)
                    .setMessage(getString(R.string.remove_ask, m.name))
                    .setNegativeButton(android.R.string.cancel, null)
                    .setPositiveButton(R.string.remove, (d, w) -> {
                        machines.remove(m);
                        WakeService.start(this);
                        list();
                    })
                    .show());
            box.addView(row);
        }
    }

    /** Wakes a machine from here, to try whether that works at all. */
    private void call(Machine m) {
        new Thread(() -> {
            boolean sent = Caller.call(this, m);
            ui.post(() -> Toast.makeText(this, sent ? R.string.sent : R.string.not_sent, Toast.LENGTH_LONG).show());
        }).start();
    }
}
