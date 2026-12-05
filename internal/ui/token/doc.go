// Package token defines Poietica's design tokens. It is pure data: no mygo
// window, no theme loading, no file access.
//
// Three layers build on each other:
//
//   - Primitive scales (colors per hue, spacing, radii, type sizes) live in the
//     theme package's derivation code and are never used by components.
//   - Semantic tokens are the field names in Set: background, foreground,
//     border, roles, text styles, spacing, sizes, motion, syntax, diff and
//     terminal colors. Components use only these.
//   - Component tokens (button heights, row heights) live inside the component
//     that needs them and never enter Set.
package token
