import path from "node:path";
import tailwindcss from "@tailwindcss/vite";
import { tanstackRouter } from "@tanstack/router-plugin/vite";
import react from "@vitejs/plugin-react";
import { loadEnv } from "vite";
import { defineConfig } from "vitest/config";

const gateway = "http://localhost:8080";

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), "");
  const mockApi = env.VITE_MOCK_API === "true";
  const proxy = mockApi
    ? undefined
    : {
        "/api": { target: gateway, changeOrigin: true },
        "/auth": { target: gateway, changeOrigin: true },
      };

  return {
    plugins: [
      tanstackRouter({
        target: "react",
        autoCodeSplitting: false,
        routeFileIgnorePattern: "\\.(test|spec)\\.(t|j)sx?$",
      }),
      react(),
      tailwindcss(),
    ],
    resolve: {
      alias: {
        "@": path.resolve(import.meta.dirname, "./src"),
      },
    },
    server: {
      port: 5173,
      proxy,
    },
    preview: {
      port: 4173,
      proxy,
    },
    test: {
      environment: "jsdom",
      setupFiles: "./src/test/setup.ts",
      include: ["src/**/*.test.ts", "src/**/*.test.tsx"],
      css: false,
    },
  };
});
