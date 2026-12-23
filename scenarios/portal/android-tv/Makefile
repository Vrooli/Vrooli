# Portal Android TV launcher — build, install and verify.
#
# The TV app is a separate artifact from the Portal scenario lifecycle. It needs
# the Android SDK and installs over ADB, so these targets are deliberately not
# part of `vrooli scenario`.
#
# Profiles live in vrooli-native.json and are selected here, never guessed:
#   daily   - the installed launcher (package com.vrooli.portal.tv.home, Home enabled)
#   preview - a side-by-side build (package com.vrooli.portal.tv, Home disabled)
# A plain `gradle :app:assembleDebug` reads `default_profile`; use
# `make PROFILE=preview` (or `-Pprofile=preview`) to build the other one.
#
# Signing. The launcher on the TV is release-signed with the Vrooli upload key.
# This checkout only holds the debug key, so `make install` cannot update a
# release build in place: Android refuses a different signature. When the upload
# key is available, build and install a release instead:
#   gradle :app:assembleRelease -Dvrooli.android.signing.properties=<file>
#   adb install -r app/build/outputs/apk/release/app-release.apk
# Without it, `make install` explains the uninstall-first path.

ANDROID_SDK ?= $(HOME)/.vrooli/resources/android-sdk
GRADLE      ?= gradle
ADB         ?= adb
PROFILE     ?= daily
DEVICE      ?=
APK         := app/build/outputs/apk/debug/app-debug.apk
ADB_SERIAL  := $(if $(DEVICE),-s $(DEVICE),)

.PHONY: help build apk install verify clean

.DEFAULT_GOAL := help

help: ## Show the supported Android TV entrypoints
	@printf "Portal Android TV launcher\n\n"
	@printf "  make build              Build the %s profile (PROFILE=daily|preview)\n" "$(PROFILE)"
	@printf "  make apk                Print the built APK path\n"
	@printf "  make install            Build, then install over ADB (DEVICE=<serial> to pin one)\n"
	@printf "  make verify             Run the launcher policy checks\n"
	@printf "  make clean              Remove the build directory\n"
	@printf "\nThe SDK defaults to %s; override with ANDROID_SDK=...\n" "$(ANDROID_SDK)"

build: ## Build the selected profile
	@test -d "$(ANDROID_SDK)/platforms" || { echo "Android SDK not found at $(ANDROID_SDK); set ANDROID_SDK=..."; exit 1; }
	ANDROID_HOME="$(ANDROID_SDK)" ANDROID_SDK_ROOT="$(ANDROID_SDK)" \
		$(GRADLE) :app:assembleDebug -Pprofile=$(PROFILE) --console=plain

apk: ## Print the built APK path
	@echo "$(CURDIR)/$(APK)"

install: build ## Build and install over ADB
	@$(ADB) $(ADB_SERIAL) install -r "$(APK)" || { \
		echo; \
		echo "Install failed. The TV launcher is release-signed, so a debug build needs:"; \
		echo "  adb $(ADB_SERIAL) uninstall com.vrooli.portal.tv.home"; \
		echo "  adb $(ADB_SERIAL) install \"$(APK)\""; \
		echo "then re-arm the Home override:"; \
		echo "  device-control POST /api/v1/surfaces/<tv-id>/launcher {\"action\":\"repair\"}"; \
		exit 1; }

verify: ## Run the launcher policy checks
	ANDROID_HOME="$(ANDROID_SDK)" ANDROID_SDK_ROOT="$(ANDROID_SDK)" \
		$(GRADLE) verifyNavigation verifyHomeOverride verifyLauncherHealthPolicy verifyLivingSceneMotion verifyWebViewAudioPermissionPolicy --console=plain

clean: ## Remove the build directory
	@rm -rf build app/build
