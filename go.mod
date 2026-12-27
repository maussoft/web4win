module github.com/maussoft/web4win

go 1.27.4

require (
	github.com/andybalholm/brotli v1.3.0
	github.com/dop251/goja v0.0.0-20261213222414-9017140e7b25
	github.com/evanw/esbuild v0.28.2
	github.com/go-text/typesetting v0.3.5
	github.com/jwijenbergh/puregotk v0.0.0-20260226105427-9f1e25f8cc03
	github.com/rodrigocfd/windigo v0.2.7
	github.com/srwiley/oksvg v0.0.0-20221011165216-be6e8873101c
	github.com/srwiley/rasterx v0.0.0-20220730225603-2ab79fcdd4ef
	github.com/tdewolff/parse/v2 v2.25.0
	golang.org/x/image v0.48.0
	golang.org/x/net v0.63.0
	golang.org/x/sys v0.50.0
	golang.org/x/text v0.44.0
)

require (
	github.com/dlclark/regexp2/v2 v2.11.0 // indirect
	github.com/go-sourcemap/sourcemap v2.1.3+incompatible // indirect
	github.com/google/pprof v0.0.0-20230207041349-798e818bf904 // indirect
	github.com/jwijenbergh/purego v0.0.0-20251017112123-b71757b9ba42 // indirect
)

replace github.com/dlclark/regexp2/v2 => ./third_party/regexp2
