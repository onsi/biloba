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
