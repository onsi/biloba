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
// Chrome has no WebGL without it.  On Windows it still has: Chrome falls back to WARP, Direct3D 11's
// own software renderer.
func UnsafeSwiftShaderEnabled(mode ChromeMode, override *bool) bool {
	if override != nil {
		return *override
	}
	return mode == ChromeModeHeadlessShell || mode == ChromeModeHeadless
}

// GPUFlag is the Chrome switch that gives a headless Chrome the machine's GPU for WebGL.  On macOS
// and Windows, chrome-headless-shell renders WebGL in software without it even where a GPU is present.
const GPUFlag = "enable-gpu"

// GPUEnabled decides whether a launch passes --enable-gpu.
//
// override is the tri-state knob, off by default: nil and a pointer to false leave it off, a pointer
// to true turns it on.  It sits beside --enable-unsafe-swiftshader rather than replacing it, so a
// machine with no GPU still gets WebGL from SwiftShader.  Full headless Chrome on macOS and Windows
// renders on the GPU without it; on Linux it may not.
func GPUEnabled(override *bool) bool {
	return override != nil && *override
}

// DescribeChrome renders the one line both clients put in failure output: the browser's product
// string and the executable it is running, whichever of the two is known.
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

// ChromeNotice is the line both clients print once per run to say which Chrome they launched.  It is
// "" when neither the product nor the executable is known.
func ChromeNotice(mode ChromeMode, product, executablePath string) string {
	if DescribeChrome(product, executablePath) == "" {
		return ""
	}
	kind := "chrome-headless-shell"
	if mode != ChromeModeHeadlessShell {
		kind = "full Chrome"
	}
	return "Biloba: using " + kind + " " + DescribeChrome(product, executablePath)
}
