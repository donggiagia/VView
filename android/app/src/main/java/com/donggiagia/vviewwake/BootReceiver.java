package com.donggiagia.vviewwake;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;

/** Goes on waiting for calls after the phone, or the app, has started anew. */
public final class BootReceiver extends BroadcastReceiver {
    @Override
    public void onReceive(Context c, Intent i) {
        String a = i.getAction();
        if (Intent.ACTION_BOOT_COMPLETED.equals(a) || Intent.ACTION_MY_PACKAGE_REPLACED.equals(a)) {
            WakeService.start(c);
        }
    }
}
