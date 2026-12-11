# Kiln's UI standard

The written standard for Kiln's page (ADR 0015): review sends a card back only for a broken rule below, and the implementing run gets this file before it writes code. The rules come from the visual design session of 2026-12-08, where the developer tried a mockup with settings until satisfied. The values they name are in `docs/ui-tokens.css`. The developer changes a rule; an agent does not (ADR 0015, rule 5).

The direction: Kiln looks and feels as native to macOS 26 and 27 as a web page can, in its own window from Safari's Add to Dock.

## Look

1. **System font, system accent, Phosphor icons.** Text uses `system-ui`; no font file is shipped, as Apple's font licence forbids shipping San Francisco. The accent is `AccentColor`, the one set in System Settings; text on it is white, never `AccentColorText`, which Safari answers with black. Icons are Phosphor (MIT), regular weight, filled for a state that wants attention, and on a stage's chip; SF Symbols are not used.
2. **Light and dark, contrast, transparency and motion follow macOS.** Kiln has no setting of its own for them. `color-scheme` matches the appearance, so the browser's own scrollbars and controls match too.
3. **Glass only on the floating layer:** sidebar, toolbar, popovers, sheets and dialogs. Never on content. Sheets and dialogs stay at least 80% opaque, as they carry content.
4. **One filled accent button per card, sheet or dialog,** for its main action. Other buttons are gray; in a list of rows the main action is gray with accent text. The Inbox's count is the only accent capsule; every other count is gray.
5. **The board's columns are wells:** a column body is a slightly darker area, and its tiles sit on it.
6. **Motion is a macOS spring** (`--spring`), only on what moves in or out: the inspector, sheets, dialogs. Nothing that is used all day animates, except a running card's bar. With reduced motion, nothing moves.

## Controls

7. **A selection never changes a control's width.** A segmented control or tab keeps one font weight whether selected or not.
8. **A control fits on one line without cutting a label.** When there is no room, the tab strip scrolls; it never shows "…" in a label.
9. **An on/off button shows its state** with a gray background and the filled icon. A button that switches between two actions, such as pause and resume, shows the other action's icon instead.
10. **A button that opens a dialog has no "…".** Every dialog has Cancel, so a click never acts at once.
11. **A pane keeps room for its scrollbar** (`scrollbar-gutter: stable`), so nothing shifts when it starts to scroll. A pane that never scrolls one way keeps no room for it.
12. **Keyboard shortcuts appear as plain glyphs,** such as ⌘↩, without key caps.

## Text and numbers

13. **A link that leaves Kiln carries ↗**; a link inside Kiln, such as to another card, does not. The ↗ never wraps onto a line of its own.
14. **A long name is cut with "…" and shown whole on hover:** repo, branch, file and line. A title wraps, up to three lines on a tile. A reason in a row of the Inbox stops at two lines; the card shows it whole.
15. **Numbers and amounts are never cut or broken.** Counts and amounts have thousands separators; a count of one takes the singular ("1 file"). Times use one form everywhere ("5 h 1 min", "1 d 2 h").
16. **A separator "·" never starts a line.**
17. **Kiln's words are CONTEXT.md's.** The parts of the page are the Human Interface Guidelines' names: sidebar, toolbar, inspector, sheet, popover. The first screen is "Inbox"; "needs you" stays the name of its section for cards that wait for the developer.

## Layout

18. **Nothing scrolls sideways that is not meant to:** only the board, a diff, a document's table and a tab strip with no room. A column never scrolls sideways by itself. The board ends a margin after its last column.
19. **In a narrow window the inspector lies over the content** instead of pushing it aside; a wide inspector is never narrower than the normal one.
20. **Only what Kiln has.** The page shows no figure or control for a feature that is not built, such as a ceiling before the ceilings card.

## Checked before review

Each card that changes the page is tried with the worst-case data as well as the normal data: long repo, branch and file names; titles in Japanese, Hebrew and with emoji; counts in the thousands; costs over $100,000; exactly one of each thing; and nothing at all. That run covers light and dark, WebKit and Chromium, and windows of 1440, 1024 and 800 pixels.
