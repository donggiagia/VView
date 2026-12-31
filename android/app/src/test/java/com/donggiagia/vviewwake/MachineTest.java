package com.donggiagia.vviewwake;

import static org.junit.Assert.assertArrayEquals;
import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertThrows;

import org.junit.Test;

import java.net.Inet4Address;
import java.net.InetAddress;
import java.util.Arrays;

import okio.ByteString;

public class MachineTest {
    private static final String KEY = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8";
    private static final String LINK = "vview-wake://add?k=" + KEY + "&m=0102030405ff&n=M%C3%A1y+%26+t%C3%B4i&s=wss%3A%2F%2Fvview.example%2Fws&v=1";

    // The same numbers as in internal/wake/wake_test.go.
    private static final byte[] CALL = ByteString.decodeHex("0000019b700000000102030405060708"
            + "189216a57c00e5393ae7ba681b7fcd57d4992e754f7ad7675dcf4f7e5275eaf1").toByteArray();
    private static final long AT = 0x19b70000000L;

    @Test
    public void agreesWithVView() {
        Machine m = Machine.parse(LINK);
        assertEquals("Máy & tôi", m.name);
        assertEquals("wss://vview.example/ws", m.server);
        assertEquals("T0h0Y9kMwJwRBRcJ3SMQ9g", m.topic());
        assertEquals(Machine.Verdict.GOOD, m.check(CALL, AT + 600_000));
        assertEquals(Machine.Verdict.CLOCK, m.check(CALL, AT + 3_600_000));
        assertEquals(Machine.Verdict.CLOCK, m.check(CALL, AT - 3_600_000));
        assertEquals(Machine.Verdict.FALSE, m.check(Arrays.copyOf(CALL, 47), AT));
        byte[] bad = CALL.clone();
        bad[3] ^= 1;
        assertEquals(Machine.Verdict.FALSE, m.check(bad, AT));
    }

    @Test
    public void refusesOtherCodes() {
        for (String s : new String[]{"", "https://example.com", "vview-wake://add", LINK.replace("v=1", "v=2"), LINK.replace("0102", "01"),
                LINK.replace(KEY, "AAEC"), LINK.replace("wss", "file"), "vview-wake://add?%zz"}) {
            assertThrows(s, IllegalArgumentException.class, () -> Machine.parse(s));
        }
    }

    @Test
    public void packet() {
        byte[] p = Machine.parse(LINK).magicPacket();
        assertEquals(102, p.length);
        assertArrayEquals(ByteString.decodeHex("ffffffffffff0102030405ff0102030405ff").toByteArray(), Arrays.copyOf(p, 18));
        assertArrayEquals(ByteString.decodeHex("0102030405ff").toByteArray(), Arrays.copyOfRange(p, 96, 102));
    }

    @Test
    public void broadcast() throws Exception {
        Inet4Address ip = (Inet4Address) InetAddress.getByName("192.168.1.37");
        assertEquals("192.168.1.255", Machine.broadcast(ip, 24).getHostAddress());
        assertEquals("192.168.3.255", Machine.broadcast(ip, 22).getHostAddress());
        assertEquals("192.168.1.37", Machine.broadcast(ip, 32).getHostAddress());
    }
}
