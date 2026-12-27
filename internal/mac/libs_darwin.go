//go:build darwin && !applestub

package mac

const (
	libSystem         = "/usr/lib/libSystem.B.dylib"
	libCoreFoundation = "/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation"
	libIOKit          = "/System/Library/Frameworks/IOKit.framework/IOKit"
	libIOReport       = "/usr/lib/libIOReport.dylib"
)
