# NSGo patches

Apply the patch to the NSGo tag pinned in [`go.mod`](../../go.mod). See the [workspace setup](../../README.md#准备依赖目录) for checkout and build commands.

`0001` adds `updates.mirrors` so Android, Linux and macOS try appcasts and same-origin update packages from ordered sources, then fall back to the original URL. Android and Linux use NSGo's resumable downloader and verify each package. On macOS a loopback relay serves the appcast and streams the package to Sparkle, which verifies it and performs the update.

The release workflow publishes appcasts. Before publishing `nsgo-update.yaml`, merge the platform manifests and sign the result using the hashes and sizes of the final installers. Android recompresses and signs the APK after NSGo generates the manifest.

## Upgrading NSGo

[`v0.6.1-nightly.20261215`](https://github.com/nsgo-dev/nsgo/releases/tag/v0.6.1-nightly.20261215) includes the iOS bundle lookup, Android predictive back, macOS scale, AppKit and mouse-up changes previously carried in patches `0002`–`0006`.

This nightly ships an older Android runtime than its Java sources. Keep `rebuild-android-runtime` enabled in CI and Release until the following checks agree on a fresh patched checkout. Run them from the NSGo directory before rebuilding.

```sh
runtime=internal/platform/android/runtime
sh "$runtime/build.sh" --print-source-hash
cat "$runtime/source.sha256"
unzip -p "$runtime/classes.jar" META-INF/nsgo-runtime.sha256
```

Drop `0001` once the [upstream mirror implementation](https://github.com/nsgo-dev/nsgo/issues/4340) covers the app's update channels. Remove the `../nsgo` replacement once all patches have been removed and the packaged Android runtime matches the sources.

Local development can select a separate patched framework worktree with a Go workspace. Keep that workspace file local.
