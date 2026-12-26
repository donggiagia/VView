import workersLint from "@cloudflare/oxlint-config/vite-plus";
import { cloudflare } from "@cloudflare/vite-plugin";
import { defineConfig } from "vite-plus";

export default defineConfig({
	plugins: [cloudflare()],
	fmt: { useTabs: true },
	lint: {
		extends: [workersLint],
		env: workersLint.env,
		ignorePatterns: workersLint.ignorePatterns,
		options: { typeAware: true, typeCheck: true },
		overrides: [
			{
				// `import * as entrypoint` lets defineConfig infer the Worker's types.
				// cf only reads the entrypoint's path and doesn't load the module.
				files: ["cloudflare.config.ts"],
				rules: { "import/no-namespace": "off" },
			},
			{
				files: ["test/**"],
				rules: {
					curly: "off",
					"no-promise-executor-return": "off",
					"typescript/no-unsafe-type-assertion": "off",
					"quality/no-chained-type-assertions": "off",
					"unicorn/consistent-function-scoping": "off",
					"unicorn/numeric-separators-style": "off",
				},
			},
			{
				// A client's message is unknown until parse() has looked at it.
				files: ["src/protocol.ts"],
				rules: { "quality/no-unsafe-dictionary-type": "off" },
			},
			{
				// Workers Logs captures console output from the Worker.
				files: ["src/**"],
				rules: {
					"no-console": ["error", { allow: ["log", "warn", "error"] }],
				},
			},
		],
	},
});
