# Prepare a branded Google Play package

For a web project, place an opaque 1024 × 1024 PNG called `mobile-icon.png` (10 MiB maximum) beside `index.html` in the compiled bundle. Avoid symlinks and include only public assets. Keep the registered package name stable and increment the version code for each upload. Supply a numeric version with up to three components.

Send the following shape to `POST /api/v1/android/generate` on the packaging host.

```json
{
  "source_ref": "/work/books/dist",
  "store_prep": "true",
  "package_name": "org.example.books",
  "app_name": "Books & Me",
  "version_name": "2.3.1",
  "version_code": "89"
}
```

For the CLI, use `ANDROID_SOURCE_REF`, `ANDROID_STORE_PREP=true`, `ANDROID_ARTIFACT_PACKAGE`, `ANDROID_ARTIFACT_APP`, `ANDROID_ARTIFACT_VERSION` and `ANDROID_ARTIFACT_VERSION_CODE` with `scenario-to-android android generate`. Native Android projects manage their own launcher assets. The store preparation flag is for web projects only.

Check `branded_icon` and `project_path` in the result. The launcher, splash screen and shortcut use a 192-pixel xxxhdpi resource. The 512-pixel listing image is in `store/google-play-icon.png` under that project. The home shortcut uses the package name as its scheme with underscores converted to dashes, for example `org.example.books://home`. The color palette in `brand_source` is independent of the icon. Previews can omit the icon. Store preparation rejects placeholder identity and sideload distribution.

When authorized to build a signed release on a provisioned host, include `"signing":"required"` in the request to `POST /api/v1/android/build`, or use `ANDROID_SIGNING=required` with `scenario-to-android android build`. The existing Android signing service supplies the upload identity. Never put keys or passwords in the source bundle. Check the APK on a device and prepare the AAB and listing image for Play Console. Upload, closed testing, production access and staged rollout remain separate steps.
