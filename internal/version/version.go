// Package version はビルド時に埋め込むバージョン文字列を持つ。
package version

// Version は -ldflags "-X github.com/y-maeda1116/toil-buster-cli/internal/version.Version=..." で上書きする。
var Version = "0.1.0"
