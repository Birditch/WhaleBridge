// Package term gives colour to what a person reads in a terminal, and leaves
// everything else as it is.
//
// Whether a stream gets any is decided here, for each stream by itself: see
// For. The callers never name a colour. They say what a piece of text is: in
// order, waiting, broken, beside the point, something to type. The colours
// are the basic ones every terminal has and its owner chose, so they read on
// a light background and on a dark one.
//
// Colour is never the only thing that says something. The words and marks are
// the same without it, byte for byte.
//
// An escape sequence takes no room on the screen but counts as characters:
// text that stands in a column is padded first and styled after.
package term
