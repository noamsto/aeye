# Non-D2 producers

Hand a finished SVG over with `aeye publish-diagram <state-dir>/images/diagrams/src/<name>.svg`
(`.png` also works, without vector zoom). Animation classes:

- `aeye-flow` on a path or its group: dots flow along the path direction.
- `aeye-pulse` on a shape: opacity pulse.
- `aeye-glow` on a shape: soft brighten.
- `aeye-once` on any element: play the animation once, then hold the final
  frame. `aeye-loops-N` plays it N times (N from 1, max 1000; `aeye-loops-0` or
  an unparsable N = infinite). Absent = loops forever. Only affects an SVG that
  animates. A re-attach (resize, focus or window switch, theme switch,
  republish) replays the loops. In D2 put it in the shape's or edge's `class:`:
  `class: aeye-once`, or `class: [good; aeye-once]` next to a role class. A
  second `class:` key silently replaces the first (`class: good; class:
  aeye-once` keeps only `aeye-once`).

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
