//go:build !ohos

package version

import "runtime"

const Platform = runtime.GOOS
