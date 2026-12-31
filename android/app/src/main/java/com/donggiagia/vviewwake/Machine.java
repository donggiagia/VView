package com.donggiagia.vviewwake;

import java.net.Inet4Address;
import java.net.InetAddress;
import java.net.URI;
import java.net.URLDecoder;
import java.net.UnknownHostException;
import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;
import java.security.GeneralSecurityException;
import java.security.MessageDigest;
import java.util.Arrays;
import java.util.HashMap;
import java.util.Map;

import javax.crypto.Mac;
import javax.crypto.spec.SecretKeySpec;

import okio.ByteString;

/** A computer this phone may wake. The same as internal/wake of VView, seen from the phone. */
final class Machine {
    private static final int HEAD = 16, CALL = HEAD + 32;
    private static final long SLACK = 15 * 60_000;

    enum Verdict { GOOD, FALSE, CLOCK }

    final String server, key, mac, name;
    private final byte[] secret, address;

    /** Throws IllegalArgumentException if anything is not as it should be. */
    Machine(String server, String key, String mac, String name) {
        if (server == null || !server.matches("wss?://[^/\\s]+/ws")) {
            throw new IllegalArgumentException("server");
        }
        ByteString k = key == null ? null : ByteString.decodeBase64(key);
        if (k == null || k.size() != 32) {
            throw new IllegalArgumentException("key");
        }
        if (mac == null || !mac.matches("[0-9a-f]{12}")) {
            throw new IllegalArgumentException("mac");
        }
        this.server = server;
        this.key = key;
        this.mac = mac;
        this.name = name == null || name.trim().isEmpty() ? mac : name.trim();
        secret = k.toByteArray();
        address = ByteString.decodeHex(mac).toByteArray();
    }

    /** Reads the text of the QR code that VView shows. */
    static Machine parse(String link) {
        try {
            URI u = new URI(link.trim());
            if (!"vview-wake".equals(u.getScheme()) || u.getRawQuery() == null) {
                throw new IllegalArgumentException("not ours");
            }
            Map<String, String> q = new HashMap<>();
            for (String part : u.getRawQuery().split("&")) {
                String[] kv = part.split("=", 2);
                q.put(kv[0], kv.length < 2 ? "" : URLDecoder.decode(kv[1], "UTF-8"));
            }
            if (!"1".equals(q.get("v"))) {
                throw new IllegalArgumentException("version");
            }
            return new Machine(q.get("s"), q.get("k"), q.get("m"), q.get("n"));
        } catch (java.net.URISyntaxException | java.io.UnsupportedEncodingException e) {
            throw new IllegalArgumentException(e);
        }
    }

    private byte[] sign(String context, byte[] data) {
        try {
            Mac h = Mac.getInstance("HmacSHA256");
            h.init(new SecretKeySpec(secret, "HmacSHA256"));
            h.update(context.getBytes(StandardCharsets.UTF_8));
            return h.doFinal(data);
        } catch (GeneralSecurityException e) {
            throw new IllegalStateException(e);
        }
    }

    /** The name under which the server passes on calls to this machine. */
    String topic() {
        byte[] t = Arrays.copyOf(sign("vview-wake-topic-v1", new byte[0]), 16);
        return ByteString.of(t).base64Url().replace("=", "");
    }

    /** Whether a call comes from someone who has the key, and is new. */
    Verdict check(byte[] call, long now) {
        if (call.length != CALL) {
            return Verdict.FALSE;
        }
        byte[] head = Arrays.copyOf(call, HEAD);
        if (!MessageDigest.isEqual(sign("vview-wake-call-v1", head), Arrays.copyOfRange(call, HEAD, CALL))) {
            return Verdict.FALSE;
        }
        return Math.abs(now - ByteBuffer.wrap(head).getLong()) <= SLACK ? Verdict.GOOD : Verdict.CLOCK;
    }

    /** What a sleeping network adapter listens for. */
    byte[] magicPacket() {
        byte[] p = new byte[6 + 16 * 6];
        Arrays.fill(p, 0, 6, (byte) 0xff);
        for (int i = 6; i < p.length; i += 6) {
            System.arraycopy(address, 0, p, i, 6);
        }
        return p;
    }

    /** The address that reaches everyone in the network of ip. */
    static InetAddress broadcast(Inet4Address ip, int prefix) {
        int mask = prefix == 0 ? 0 : -1 << (32 - prefix);
        int all = ByteBuffer.wrap(ip.getAddress()).getInt() | ~mask;
        try {
            return InetAddress.getByAddress(ByteBuffer.allocate(4).putInt(all).array());
        } catch (UnknownHostException e) {
            throw new IllegalStateException(e);
        }
    }
}
