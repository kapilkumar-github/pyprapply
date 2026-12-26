import { defineConfig, globalIgnores } from "eslint/config";
import nextVitals from "eslint-config-next/core-web-vitals";
import nextTs from "eslint-config-next/typescript";

const eslintConfig = defineConfig([
  ...nextVitals,
  ...nextTs,
  // Override default ignores of eslint-config-next.
  globalIgnores([
    // Default ignores of eslint-config-next:
    ".next/**",
    "out/**",
    "build/**",
    "next-env.d.ts",
  ]),
  // The camera only shows the person to themselves (PRD section 3.3). Nothing in the interview code may record, stream or copy video,
  // so the browser APIs that could are not allowed there. A change that needs one has to remove this rule, in review.
  {
    files: ["components/interview/**", "lib/interview/**"],
    rules: {
      "no-restricted-globals": [
        "error",
        { name: "MediaRecorder", message: "Video must stay in the browser: never record it." },
        { name: "RTCPeerConnection", message: "Video must stay in the browser: never stream it." },
        { name: "ImageCapture", message: "Video must stay in the browser: never capture frames." },
      ],
      "no-restricted-properties": [
        "error",
        { property: "captureStream", message: "Video must stay in the browser: never copy a stream." },
        { property: "getVideoTracks", message: "Only lib/interview/camera.ts may touch video tracks." },
      ],
    },
  },
  {
    files: ["lib/interview/camera.ts"],
    rules: { "no-restricted-properties": "off" },
  },
]);

export default eslintConfig;
