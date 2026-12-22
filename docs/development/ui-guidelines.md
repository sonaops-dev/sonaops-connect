# Console and portal UI guidelines

**English** · [简体中文](../zh-CN/development/ui-guidelines.md)

## Layout and hierarchy

Use Vue 3, TypeScript and Arco Design Vue. Reuse [shared components](../../web/shared/) and locale keys. Keep operator workflows in the console and application workflows in the portal. Show the current object, its state and one primary action. Preserve native themes, semantic colors, focus and dark mode. Avoid global overrides of component internals.

Use an accessible single h1 with breadcrumb navigation. In CSS pixels use 16/24 at weight 500 for dialogs, 14/22 at 500 for sections and table headings, 14/22 at 400 for values and 13/20 at 400 for sidebar grouping. Distinguish related sections with spacing. Use real links for navigation and buttons for actions.

Place product scope controls for lists alongside the other list filters. Keep them available when the selected scope has no results, and retain the shared product context when navigating between pages.

## Forms, scrolling and focus

- Give Arco Select controls a visible caption and an accessible name. Do not wrap them in a native label: its forwarded click can immediately close the popup.
- Keep one scroll owner per region. Lock the background behind a drawer or modal. Keep headers and necessary footers visible, constrain short dialogs to 85dvh and leave the final row reachable above sticky actions and mobile keyboards.
- Label fields and units. Explain inherited defaults. Show read-only values as text. Place errors by their inputs and focus the first invalid field. Retain the same draft across form and JSON modes. Keep invalid text and show its line and column.
- Restore filters, page, scroll and focus on return. Keep loading, empty, forbidden and retry states distinct. Show missing measurements as unavailable. Present execution outcome, HTTP status and public code separately.

## Data loss and recovery

Confirm once when discarding meaningful edits, leaving one-time secrets or performing irreversible actions. Skip prompts for read-only views and reverted edits. Offer undo only for recoverable changes. Disable duplicate submissions and reconcile uncertain results before retrying. Keep credentials and request bodies out of URLs and persistent browser state.

Preserve streaming and bounded downloads. Use `File` or `FormData` for uploads. Warn that aborting a browser request may leave upstream effects. Before merging, manually verify keyboard and Escape handling, narrow screens, long values, both languages and themes, validation, permission failures and interrupted requests.
