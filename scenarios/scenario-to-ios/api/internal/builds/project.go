package builds

import (
	"bytes"
	"embed"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"

	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

//go:embed templates/*
var templates embed.FS

func templateFile(name string) string {
	data, err := templates.ReadFile("templates/" + name)
	if err != nil {
		panic(err)
	}
	return string(data)
}

type identity struct {
	BundleID, Name, Version, Build string
	SDK                            int
}

func render(root, webRoot string, id identity, icon image.Image) error {
	var name bytes.Buffer
	if err := xml.EscapeText(&name, []byte(id.Name)); err != nil {
		return err
	}
	settings := fmt.Sprintf(`PRODUCT_BUNDLE_IDENTIFIER = "%s";
 PRODUCT_NAME = App;
 CODE_SIGN_STYLE = Automatic;
 INFOPLIST_FILE = App/Info.plist;
 IPHONEOS_DEPLOYMENT_TARGET = %d.0;
 MARKETING_VERSION = %s;
 CURRENT_PROJECT_VERSION = %s;
 SWIFT_VERSION = 5.0;
 TARGETED_DEVICE_FAMILY = 1;`, id.BundleID, id.SDK, id.Version, id.Build)
	config, err := json.Marshal(map[string]string{"appId": id.BundleID, "appName": id.Name, "webDir": "public"})
	if err != nil {
		return err
	}
	files := map[string]string{
		"capacitor.config.json": string(config),
		"ios/App/App.swift":     templateFile("App.swift"),
		"ios/App.xcodeproj/xcshareddata/xcschemes/App.xcscheme": templateFile("App.xcscheme"),
		"ios/App/Info.plist":                    strings.ReplaceAll(templateFile("Info.plist"), "{{NAME}}", name.String()),
		"ios/App/Assets.xcassets/Contents.json": `{"info":{"author":"xcode","version":1}}`,
		"ios/ExportOptions.plist":               `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>method</key><string>app-store-connect</string><key>destination</key><string>export</string><key>signingStyle</key><string>automatic</string><key>manageAppVersionAndBuildNumber</key><false/></dict></plist>`,
	}
	if icon != nil {
		settings += "\n ASSETCATALOG_COMPILER_APPICON_NAME = AppIcon;"
		const icons = "ios/App/Assets.xcassets/AppIcon.appiconset/"
		files[icons+"Contents.json"] = `{"images":[{"filename":"Icon.png","idiom":"universal","platform":"ios","size":"1024x1024"}],"info":{"author":"xcode","version":1}}`
		if err := ramp.WriteMobileIcon(filepath.Join(root, icons, "Icon.png"), icon, 1024); err != nil {
			return err
		}
	}
	files["ios/App.xcodeproj/project.pbxproj"] = strings.ReplaceAll(templateFile("project.pbxproj"), "{{SETTINGS}}", settings)
	for path, content := range files {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(full, []byte(content), 0644); err != nil {
			return err
		}
	}
	return copyDir(filepath.Join(root, "public"), webRoot)
}
