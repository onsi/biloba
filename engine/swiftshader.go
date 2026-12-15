package engine

// UnsafeSwiftShaderFlag is the Chrome switch that lets a GPU-less headless Chrome fall back to
// SwiftShader, the software renderer, for WebGL.
const UnsafeSwiftShaderFlag = "enable-unsafe-swiftshader"

// UnsafeSwiftShaderEnabled decides whether a launch passes --enable-unsafe-swiftshader.
//
// override is the tri-state knob: nil means the default, a pointer to true forces the flag on and a
// pointer to false forces it off. The default is on in the two headless modes and off for headful
// Chrome, which has a real display and GPU.
//
// Chrome 159+ no longer falls back to SwiftShader for WebGL without the flag, so a GPU-less headless
// Chrome has no WebGL without it. "Unsafe" is about SwiftShader's JIT as an attack surface for
// hostile pages, which a test browser that loads only the suite's own pages does not face.
func UnsafeSwiftShaderEnabled(mode ChromeMode, override *bool) bool {
	if override != nil {
		return *override
	}
	return mode == ChromeModeHeadlessShell || mode == ChromeModeHeadless
}

// GPUFlag is the Chrome switch that gives a headless Chrome the machine's GPU for WebGL.  Without
// it chrome-headless-shell renders WebGL in software even where a GPU is present.
const GPUFlag = "enable-gpu"

// GPUEnabled decides whether a launch passes --enable-gpu.
//
// override is the tri-state knob, off by default: nil and a pointer to false leave it off, a pointer
// to true turns it on.  It sits beside --enable-unsafe-swiftshader rather than replacing it, so a
// machine with no GPU still gets WebGL from SwiftShader.  Full headless Chrome already uses the GPU,
// and headful Chrome always does.
func GPUEnabled(override *bool) bool {
	return override != nil && *override
}

// DescribeChrome renders the one line both clients put in failure output: the browser's product
// string and the executable it was launched from, whichever of the two is known.
func DescribeChrome(product, executablePath string) string {
	switch {
	case product != "" && executablePath != "":
		return product + " (" + executablePath + ")"
	case product != "":
		return product
	default:
		return executablePath
	}
}

// ChromeNotice is the line both clients print once per run to say which Chrome they launched.
func ChromeNotice(mode ChromeMode, product, executablePath string) string {
	kind := "chrome-headless-shell"
	if mode != ChromeModeHeadlessShell {
		kind = "full Chrome"
	}
	return "Biloba: using " + kind + " " + DescribeChrome(product, executablePath)
}
