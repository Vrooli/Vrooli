# Prepare a branded iPhone project

Place an opaque 1024 × 1024 PNG named `mobile-icon.png` (10 MiB maximum) beside the compiled web app’s `index.html`. Include only public assets in the bundle. Use a dedicated bundle identifier registered for this app, its customer-facing name, a numeric release version and a positive build number.

Send a JSON request to `POST /api/v1/ios/generate` on the packaging host.

```json
{
  "source_ref": "/work/books/dist",
  "parameters": {
    "store_prep": "true",
    "bundle_id": "org.example.books",
    "app_name": "Books & Me",
    "version_name": "2.3.1",
    "version_code": "89"
  }
}
```

For the CLI, set `IOS_SOURCE_REF`, `IOS_STORE_PREP=true`, `IOS_BUNDLE_ID`, `IOS_APP_NAME`, `IOS_VERSION_NAME` and `IOS_VERSION_CODE` before running `scenario-to-ios ios generate`. Preview generation can omit store fields. The response includes `project_path`, `branded_icon`, the bundle ID and versions. The server stamps store distribution into the generated web copy. Reserve `IOS_DISTRIBUTION=sideload` for separate previews.

Keep the project directory intact. The SwiftUI target in `ios/App.xcodeproj` loads its sibling `public` folder through Capacitor. Xcode resolves Capacitor and Cordova through the pinned Swift package in the project. Generation itself runs offline. The shared App scheme has Debug and Release configurations and an iPhone deployment floor of iOS 26.

## Export and review

The build endpoint runs on a provisioned Mac with Xcode, the package dependencies and signing profiles already available. Include the ten-character developer team identifier as `parameters.team_id` when sending the same request to `POST /api/v1/ios/build`. The CLI equivalent uses `IOS_TEAM_ID` and `scenario-to-ios ios build`. Keep signing material on the host.

The builder archives a release for a generic iOS device, then exports to a fresh directory with the App Store Connect method. It checks for a readable IPA with an executable, Info.plist, signature resources and web entry point, and returns its SHA-256. Those structural checks cannot prove Apple accepts the signature. Validate on the Mac and test the packaged app on a device. Upload, TestFlight distribution, review answers and release approval are separate operator actions. No command here submits the build.
