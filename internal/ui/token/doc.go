// Package token defines Veylo's design tokens. It is pure data: no mygo
// window, no theme loading, no file access.
//
// Primitive scales live in the theme package's derivation code; components
// use only the semantic tokens in Set. Component metrics stay in the
// component that needs them and never enter Set.
package token
