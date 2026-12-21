// @ts-check
import { defineConfig } from "astro/config";
import starlight from "@astrojs/starlight";
import react from "@astrojs/react";
import tailwindcss from "@tailwindcss/vite";

const repo = "https://github.com/t128n/ultrakey";

// The docs are the site: "/" is a splash landing page in the same theme.
export default defineConfig({
  integrations: [
    starlight({
      title: "Ultrakey",
      description:
        "Hold Caps Lock and press a key to send a four-modifier chord. A small, local desktop utility for macOS, Windows and Linux.",
      logo: { src: "./src/assets/icon.svg" },
      favicon: "/favicon.svg",
      social: [{ icon: "github", label: "GitHub", href: repo }],
      editLink: { baseUrl: `${repo}/edit/main/site/` },
      lastUpdated: false,
      customCss: ["./src/styles/global.css"],
      components: {
        // Shadcn buttons instead of Starlight's pill-shaped LinkButton.
        Hero: "./src/components/overrides/Hero.astro",
      },
      expressiveCode: {
        themes: ["github-dark-default", "github-light-default"],
        styleOverrides: {
          borderRadius: "0.3125rem",
          borderColor: "var(--border)",
          codeFontFamily: "var(--font-mono)",
          uiFontFamily: "var(--font-sans)",
          frames: { shadowColor: "transparent" },
        },
      },
      sidebar: [
        { label: "Home", link: "/" },
        {
          label: "Get started",
          items: [
            { label: "Install", slug: "start/install" },
            { label: "macOS setup", slug: "start/macos" },
            { label: "Windows setup", slug: "start/windows" },
            { label: "Linux setup", slug: "start/linux" },
          ],
        },
        {
          label: "Use",
          items: [
            { label: "Chords and taps", slug: "use/chords" },
            { label: "Tray menu", slug: "use/tray-menu" },
            { label: "Pause, restore and undo", slug: "use/recovery" },
            { label: "Troubleshooting", slug: "use/troubleshooting" },
          ],
        },
        {
          label: "Reference",
          items: [
            { label: "Command line", slug: "reference/cli" },
            { label: "Files and settings", slug: "reference/files" },
            { label: "Privacy and scope", slug: "reference/privacy" },
          ],
        },
      ],
    }),
    react(),
  ],
  vite: {
    plugins: [tailwindcss()],
    // Screenshots live in the repo's docs/screenshots, one level up.
    server: { fs: { allow: [".."] } },
  },
});
