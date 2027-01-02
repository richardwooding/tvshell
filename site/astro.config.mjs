// @ts-check
import { defineConfig } from "astro/config";
import starlight from "@astrojs/starlight";

// Served by GitHub Pages at https://richardwooding.github.io/tvshell/
export default defineConfig({
  site: "https://richardwooding.github.io",
  base: "/tvshell",
  integrations: [
    starlight({
      title: "tvshell",
      description:
        "A TV home screen you control: widgets, pages and wallpapers on a Raspberry Pi, driven by your TV's own remote.",
      logo: { src: "./src/assets/icon.png", alt: "" },
      favicon: "/favicon.png",
      social: [{ icon: "github", label: "GitHub", href: "https://github.com/richardwooding/tvshell" }],
      editLink: { baseUrl: "https://github.com/richardwooding/tvshell/edit/main/site/" },
      customCss: ["./src/styles/custom.css"],
      components: { SiteTitle: "./src/components/SiteTitle.astro" },
      sidebar: [
        {
          label: "Start here",
          items: [
            { label: "What is tvshell?", slug: "intro" },
            { label: "Install", slug: "install" },
            { label: "Using the admin", slug: "admin" },
          ],
        },
        {
          label: "Widgets",
          items: [
            { label: "Widget gallery", slug: "widgets" },
            { label: "Make your own widget", slug: "widgets/make" },
            { label: "Widget reference", slug: "widgets/reference" },
          ],
        },
        {
          label: "More",
          items: [
            { label: "Remote and controllers", slug: "remote" },
            { label: "Streaming apps", slug: "apps" },
            { label: "FAQ and beta notes", slug: "faq" },
          ],
        },
      ],
    }),
  ],
});
