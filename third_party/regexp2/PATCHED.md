# regexp2, patched

A copy of github.com/dlclark/regexp2/v2 v2.11.0 (MIT, see LICENSE), used
through a replace directive in go.mod.

The one change is in syntax/charclass.go: `addCaseEquivalences` looked up
the case equivalents of every rune of each range of a class, so that `.` or
`[^x]` with the i flag took about 12ms to compile, and goja compiles every
regular expression literal of a script when it compiles the script. It now
looks only at the runes that have case equivalents (`foldingRunes`).
syntax/folding_check_test.go checks that list against all of Unicode.

To update, copy the new release over this folder (without its tests and
test data) and apply the change again.
