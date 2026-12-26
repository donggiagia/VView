import { bindings, defineConfig, exports } from "cf/config";
import * as entrypoint from "./src/index.ts" with { type: "cf-worker" };

// Ways to sign in. Each stays off while its line is empty. The two client IDs
// are public; Google's secret is not, and is set like the TURN key.
const SIGN_IN = {
	googleClientID: "",
	microsoftClientID: "",
	mailFrom: "", // an address on a domain set up for Email Sending
	required: false, // true: nobody controls a machine without signing in
};

// `cf dev --mode signin` turns everything on with stand-ins. Mail is not sent:
// the terminal says which file holds it.
const TRIAL: typeof SIGN_IN = {
	googleClientID: "trial",
	microsoftClientID: "trial",
	mailFrom: "vview@example.com",
	required: true,
};

export default defineConfig(({ mode }) => {
	const signIn = mode === "signin" ? TRIAL : SIGN_IN;
	return {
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
				GOOGLE_CLIENT_ID: bindings.text<string>(signIn.googleClientID),
				GOOGLE_CLIENT_SECRET:
					mode === "production" && signIn.googleClientID !== ""
						? bindings.secret()
						: mode === "signin" && bindings.text<string>("trial"),
				MICROSOFT_CLIENT_ID: bindings.text<string>(signIn.microsoftClientID),
				MAIL:
					signIn.mailFrom !== "" &&
					bindings.sendEmail({ allowedSenderAddresses: [signIn.mailFrom] }),
				MAIL_FROM: bindings.text<string>(signIn.mailFrom),
				SIGN_IN_REQUIRED: bindings.text<string>(signIn.required ? "yes" : "no"),
				TURN_API: bindings.text("https://rtc.live.cloudflare.com/v1/turn/keys"),
				// Access to Cloudflare's TURN relay. Without it, only machines that can
				// reach each other directly connect, which is enough for local runs.
				TURN_KEY_ID: mode === "production" && bindings.secret(),
				TURN_KEY_API_TOKEN: mode === "production" && bindings.secret(),
			},
		},
	};
});
