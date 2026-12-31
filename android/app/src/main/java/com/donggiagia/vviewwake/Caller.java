package com.donggiagia.vviewwake;

import android.content.Context;
import android.net.ConnectivityManager;
import android.net.LinkAddress;
import android.net.LinkProperties;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.util.Log;

import java.io.IOException;
import java.net.DatagramPacket;
import java.net.DatagramSocket;
import java.net.Inet4Address;
import java.net.InetAddress;

/** Sends magic packets into the local network. */
final class Caller {
    private static final int[] PORTS = {9, 7};

    /** Returns whether at least one packet went out by Wi-Fi or cable. */
    @SuppressWarnings("deprecation") // a phone may prefer mobile data, so every network is looked at
    static boolean call(Context c, Machine m) {
        ConnectivityManager cm = c.getSystemService(ConnectivityManager.class);
        byte[] packet = m.magicPacket();
        boolean sent = false;
        for (Network n : cm.getAllNetworks()) {
            NetworkCapabilities can = cm.getNetworkCapabilities(n);
            LinkProperties at = cm.getLinkProperties(n);
            if (can == null || at == null || can.hasTransport(NetworkCapabilities.TRANSPORT_VPN)
                    || !(can.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) || can.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET))) {
                continue;
            }
            try (DatagramSocket s = new DatagramSocket()) {
                s.setBroadcast(true);
                n.bindSocket(s);
                sent |= send(s, packet, InetAddress.getByAddress(new byte[]{-1, -1, -1, -1}));
                for (LinkAddress a : at.getLinkAddresses()) {
                    if (a.getAddress() instanceof Inet4Address) {
                        sent |= send(s, packet, Machine.broadcast((Inet4Address) a.getAddress(), a.getPrefixLength()));
                    }
                }
            } catch (IOException e) {
                Log.w("vview", "magic packet: " + e);
            }
        }
        return sent;
    }

    private static boolean send(DatagramSocket s, byte[] packet, InetAddress to) {
        boolean sent = false;
        for (int port : PORTS) {
            try {
                s.send(new DatagramPacket(packet, packet.length, to, port));
                sent = true;
            } catch (IOException e) {
                Log.w("vview", "magic packet to " + to + ": " + e);
            }
        }
        return sent;
    }

    private Caller() {}
}
