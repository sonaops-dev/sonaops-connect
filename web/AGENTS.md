# Console and developer portal

Read [UI design standards](../docs/development/ui-guidelines.md) before UI work. Follow the shared interaction, typography, scrolling, and feedback rules. Document manual checks and any unverified flows. UI standards are development guidance only. Do not add automated UI checks to CI.

- Follow the existing Vue 3, TypeScript, and Arco Design Vue conventions. Keep console and portal behavior in their respective apps and reuse `shared/` for common API types, views, and UI conventions.
- Use existing components and locale keys where they fit. Keep English and Simplified Chinese strings in sync. Format changed source using `.prettierrc.json` and the pinned formatter listed in the verification guide.
- Keep typed client models aligned with the strict server contract. Do not add frontend fallbacks for retired formats. The server remains authoritative for permissions and published API visibility.
- Preserve streaming in browser workbenches. Use `File` or `FormData` for uploads and preserve the existing download bounds. Present the recorded execution outcome separately from the HTTP status and public result code.

## Verification

Run from the repository root. For user-facing changes, check the affected workflows manually in a browser.

```sh
pnpm install --frozen-lockfile
pnpm typecheck
pnpm build
```

[Verification and formatting](../docs/development/testing.md) / [Acceptance test instructions](../tests/AGENTS.md)
