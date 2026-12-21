## Agent skills

### Issue tracker

Issues live in GitHub Issues (`t128n/ultrakey`) via the `gh` CLI. See `docs/agents/issue-tracker-github.md`.

### Triage labels

Default five labels: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context. No `GLOSSARY.md` or `docs/adr/` exists yet; use `docs/architecture.md` for domain terms. See `docs/agents/domain.md`.

## Releases

Releases are managed with [Sweet Release](https://github.com/chattocorp/sweet-release). The repository root is one package; `prerelease: alpha` in `.sweet.yml` makes bumps produce `X.Y.Z-alpha.N`.

- Every user-facing change needs a release note, committed with the change:
  `printf 'Describe the change.\n' | sweet change . --type <type> --stdin`
- Types are configured in `.sweet.config.yml`. Add `breaking: true` to a note's frontmatter for breaking changes.
- Write notes for users of Ultrakey, not for maintainers.
- Run `sweet doctor` before finishing; it must pass.
- Do not edit versions or changelogs by hand. To prepare a release, run `sweet bump --all` and commit the result. When that commit reaches `main` and checks pass, CI tags `vX.Y.Z` and `release.yml` publishes the GitHub Release with builds for every platform.
