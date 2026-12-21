# Domain Docs

How the engineering skills should consume this repo's domain documentation when exploring the codebase.

## Current state

This is a single-context repo. It has **no** `GLOSSARY.md` and **no** `docs/adr/` yet; a glossary and ADRs may be added later.

Until then, rely on these existing docs for domain terms (engine, adapters, control path, validation constraints):

- `docs/architecture.md`: repository layout, engine contract, adapter boundary.
- `docs/validation.md`: validation constraints.
- `docs/platform/`: per-OS adapter details.

Don't invent terms the docs don't use. If a concept you need isn't defined anywhere, say so in your output.

## If a glossary or ADRs appear later

If any of these exist, read them before exploring and treat them as authoritative over the docs above:

- **`GLOSSARY.md`** at the repo root. Use its terms as defined; don't drift to synonyms it explicitly avoids.
- **`docs/adr/`**: read ADRs that touch the area you're about to work in.

If your output contradicts an existing ADR, surface it explicitly rather than silently overriding:

> _Contradicts ADR-0007 (event-sourced orders), but worth reopening because…_

Creating them needs a domain-modelling session with the maintainer; don't create them unprompted.
