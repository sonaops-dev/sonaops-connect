# Console and developer portal

- Follow the existing Vue 3, TypeScript, and Arco Design Vue conventions. Keep console and portal behavior in their respective apps and reuse `shared/` for common API types, views, and UI conventions.
- Use existing components and locale keys where they fit. Keep English and Simplified Chinese strings in sync. Format changed source using `.prettierrc.json` and the pinned formatter listed in the verification guide.
- Keep typed client models aligned with the strict server contract. Do not add frontend fallbacks for retired formats. The server remains authoritative for permissions and published API visibility.
- Preserve streaming in browser workbenches. Use `File` or `FormData` for uploads and preserve the existing download bounds. Present the recorded execution outcome separately from the HTTP status and public result code.

## Verification

Run from the repository root. Use the applicable Chromium acceptance workflow for changes to user-facing behavior.

```sh
pnpm install --frozen-lockfile
pnpm test:web-unit
pnpm typecheck
pnpm build
```

[Verification and formatting](../docs/VERIFICATION.md) / [Acceptance test instructions](../tests/AGENTS.md)
