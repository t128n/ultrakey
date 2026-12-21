# Ultrakey docs site

User documentation for Ultrakey, built with [Astro Starlight](https://starlight.astro.build/).
The docs are the site: `/` is the Overview page.

Styling follows the [t128n design language](https://github.com/t128n/design):
stock [shadcn/ui](https://ui.shadcn.com/) components (Base UI, `base-nova`,
neutral) themed by the registry's tokens. `src/styles/global.css` holds those
tokens and maps Starlight's `--sl-*` variables onto them. React islands live in
`src/components/`.

```sh
mise trust && mise install
mise run dev      # http://localhost:4321
mise run check    # astro check + build into dist/
```

Add stock components with `bunx shadcn@latest add <name>`. Pull theme changes
with `bunx shadcn@latest add t128n/design/t128n`, then reconcile
`src/styles/global.css`: it uses `[data-theme="dark"]`, not `.dark`, because
Starlight sets the theme on `<html>`.

Content lives in `src/content/docs/`. Keep it in step with the app: behavior
and copy come from `docs/` and the code, not the other way round.
