# Non-D2 producers

Hand a finished SVG over with `aeye publish-diagram <state-dir>/images/diagrams/src/<name>.svg`
(`.png` also works, without vector zoom). Animation classes:

- `aeye-flow` on a path or its group: dots flow along the path direction.
- `aeye-pulse` on a shape: opacity pulse.
- `aeye-glow` on a shape: soft brighten.

Standard animation also plays: SMIL `<animate>`, `<animateTransform>`
(translate, scale, rotate), `<set>`, and CSS `@keyframes` + `animation` on tag,
`.class`, `#id` selectors or inline `style`. Loop = LCM of durations, capped at
12 s (else the longest); hooks complete one cycle per loop. Use finite,
repeating durations that divide each other. Unsupported pieces
(`<animateMotion>`, spline timing) stay static.

The file is shown as-is in light and dark themes (no theme, palette or contrast
pass), so give it an opaque background. The producer's inline `style` beats
these rules. Text without a `font-family` renders in the diagram font
(`AEYE_D2_FONT`).
