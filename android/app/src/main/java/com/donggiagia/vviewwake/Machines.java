package com.donggiagia.vviewwake;

import android.content.Context;
import android.content.SharedPreferences;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;

/** The computers that were paired, kept in the app's own storage. */
final class Machines {
    private final SharedPreferences prefs;

    Machines(Context c) {
        prefs = c.getSharedPreferences("machines", Context.MODE_PRIVATE);
    }

    List<Machine> all() {
        List<Machine> list = new ArrayList<>();
        try {
            JSONArray a = new JSONArray(prefs.getString("list", "[]"));
            for (int i = 0; i < a.length(); i++) {
                JSONObject o = a.getJSONObject(i);
                list.add(new Machine(o.getString("s"), o.getString("k"), o.getString("m"), o.getString("n")));
            }
        } catch (JSONException | IllegalArgumentException e) {
            android.util.Log.w("vview", "saved machines: " + e);
        }
        return list;
    }

    /** Adds a machine, in place of what was known about the same one. */
    void add(Machine m) {
        List<Machine> list = all();
        list.removeIf(x -> x.mac.equals(m.mac));
        list.add(m);
        save(list);
    }

    void remove(Machine m) {
        List<Machine> list = all();
        list.removeIf(x -> x.mac.equals(m.mac));
        save(list);
    }

    private void save(List<Machine> list) {
        JSONArray a = new JSONArray();
        try {
            for (Machine m : list) {
                a.put(new JSONObject().put("s", m.server).put("k", m.key).put("m", m.mac).put("n", m.name));
            }
        } catch (JSONException e) {
            throw new IllegalStateException(e);
        }
        prefs.edit().putString("list", a.toString()).apply();
    }
}
