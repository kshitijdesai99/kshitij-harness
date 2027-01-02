# Accessibility

## Commitment

We aim to make `kh` usable across both terminal and browser workflows. Accessibility improvements are welcome alongside feature and reliability work.

## Supported environments

- **Web UI (`kh ui`):** Modern desktop browsers (Chrome, Firefox, Safari, Edge).
- **CLI (`kh`):** Standard Unix terminals on macOS and Linux.

## Known limitations

`kh` has not undergone a formal WCAG audit. Current known limitations include:

- **Web UI (`kh ui`):** Some interactive controls, panels, and dialogs may have keyboard navigation, focus management, color contrast, or screen-reader labeling gaps.
- **Interactive terminal modes:** Terminal rendering uses ANSI escape sequences and dynamic layouts that may behave inconsistently with screen readers or custom high-contrast terminal themes.
- **Visual diagrams:** Architecture and flow diagrams under `diagrams/` are visual SVG files and may lack complete text alternatives in every context.

## Reporting accessibility barriers

If you encounter an accessibility barrier, open a [GitHub Issue](https://github.com/kshitijdesai99/kshitij-harness/issues/new/choose) describing:

- The task you were trying to complete
- The barrier you encountered
- Your operating system, browser or terminal emulator, and assistive technology
