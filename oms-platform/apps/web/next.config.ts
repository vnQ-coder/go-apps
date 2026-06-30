import path from "node:path";
import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  // Emit a self-contained server bundle (.next/standalone) for small, fast
  // container images — the recommended output mode for Docker deployment.
  output: "standalone",
  // In a monorepo, point file tracing at the workspace root so the standalone
  // bundle resolves shared/hoisted dependencies correctly.
  outputFileTracingRoot: path.join(__dirname, "../../"),
};

export default nextConfig;
