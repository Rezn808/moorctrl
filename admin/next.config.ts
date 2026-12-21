import path from "path";
import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  output: "standalone",
  // Pin the tracing root to this app so a lockfile in a parent directory does
  // not change the standalone output layout.
  outputFileTracingRoot: path.resolve(process.cwd()),
};

export default nextConfig;
