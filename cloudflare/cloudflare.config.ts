import { bindings, defineConfig, exports } from "cf/config";
import * as entrypoint from "./src/index.ts" with { type: "cf-worker" };

export default defineConfig(({ mode }) => ({
	worker: {
		name: "vview",
		compatibilityDate: "2026-12-17",
		entrypoint,
		domains: ["vview.donggiagia.com"],
		workersDev: false,
		previewUrls: false,
		observability: { enabled: true },
		exports: { Hub: exports.durableObject({ storage: "sqlite" }) },
		env: {
			// New connections and attempts to reach a machine, per source address.
			HELLOS: bindings.rateLimit({
				namespace: "8750",
				simple: { limit: 120, period: 60 },
			}),
			CONNECTS: bindings.rateLimit({
				namespace: "8751",
				simple: { limit: 20, period: 60 },
			}),
			NEW_IDS_PER_HOUR: bindings.json(mode === "production" ? 30 : 1000),
			TURN_API: bindings.text("https://rtc.live.cloudflare.com/v1/turn/keys"),
			// Access to Cloudflare's TURN relay. Without it, only machines that can
			// reach each other directly connect, which is enough for local runs.
			TURN_KEY_ID: mode === "production" && bindings.secret(),
			TURN_KEY_API_TOKEN: mode === "production" && bindings.secret(),
		},
	},
}));
