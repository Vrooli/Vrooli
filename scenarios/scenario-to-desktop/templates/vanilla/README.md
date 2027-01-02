# Vanilla Desktop App Template

This template provides a production-ready Electron application foundation with a modular, testable architecture. It transforms any Vrooli scenario into a cross-platform desktop application.

## Template Structure

```
vanilla/
├── main.ts                 # Main Electron process (orchestrator)
├── preload.ts              # Secure IPC bridge for renderer
├── splash.html             # Loading screen with error display
├── splash-preload.ts       # Splash window IPC bridge
├── package.json.template   # Build configuration template
├── tsconfig.json           # TypeScript settings
├── vitest.config.ts        # Test configuration
├── eslint.config.js        # Linting rules
│
├── auth/                   # Authentication module
│   ├── index.ts            # Public API exports
│   ├── types.ts            # Interfaces and types
│   ├── manager.ts          # AuthManager implementation
│   └── __tests__/          # Unit tests
│
├── bundle/                 # Bundle validation module
│   ├── index.ts            # Public API exports
│   ├── types.ts            # Manifest types
│   ├── validator.ts        # Manifest validation
│   └── __tests__/          # Unit tests
│
├── ipc/                    # Inter-process communication module
│   ├── index.ts            # Public API exports
│   ├── types.ts            # Channel definitions
│   ├── handlers.ts         # IPC handler registration
│   ├── renderer-authority.ts # Owned origin/frame and navigation policy
│   ├── channels.ts         # Channel constants
│   └── __tests__/          # Unit tests
│
├── runtime/                # Bundled runtime management module
│   ├── index.ts            # Public API exports
│   ├── types.ts            # Runtime types
│   ├── control-client.ts   # HTTP client for runtime API
│   ├── exit-tracker.ts     # Process exit monitoring
│   └── __tests__/          # Unit tests
│
├── splash/                 # Splash screen management module
│   ├── index.ts            # Public API exports
│   ├── types.ts            # Splash status types
│   ├── manager.ts          # SplashWindowManager
│   ├── server-readiness.ts # Server health checking
│   └── __tests__/          # Unit tests
│
├── storage/                # App data storage module
│   ├── index.ts            # Public API exports
│   ├── types.ts            # Storage interfaces
│   ├── app-storage.ts      # File operations
│   └── __tests__/          # Unit tests
│
├── telemetry/              # Deployment analytics module
│   ├── index.ts            # Public API exports
│   ├── types.ts            # Event types
│   ├── recorder.ts         # Event recording
│   ├── uploader.ts         # Telemetry upload
│   └── __tests__/          # Unit tests
│
├── window-state/           # Window persistence module
│   ├── index.ts            # Public API exports
│   ├── types.ts            # State interfaces
│   ├── manager.ts          # WindowStateManager
│   ├── storage.ts          # State file I/O
│   ├── display.ts          # Display enumeration
│   ├── validator.ts        # Pure validation functions
│   └── __tests__/          # Unit tests
│
├── test-utils/             # Shared testing utilities
│   ├── index.ts            # Public API exports
│   ├── electron-mocks.ts   # Electron API mocks
│   ├── fs-mocks.ts         # Filesystem mocks
│   ├── async-helpers.ts    # Test timing utilities
│   └── setup.ts            # Test setup
│
├── examples/               # Feature implementation examples
│   ├── file-operations.ts  # Native file dialogs
│   ├── native-menus.ts     # Application menus
│   ├── notifications.ts    # System notifications
│   └── README.md           # Examples documentation
│
└── scripts/                # Build helper scripts
    ├── after-pack.js
    └── setup-dmg-license.js
```

---

## Core Modules

### Saving data from installed apps

Installed apps use ordinary Blob downloads with a user gesture. The window
accepts matching JSON, CSV, calendar and PDF exports up to 64 MiB. The
renderer has no access to native paths or the main window's IPC.

During `will-download`, give Chromium a fresh file inside a private
directory in the current desktop profile. Opening a synchronous dialog here
can let Chromium start a second chooser. On completion, verify the item and
length, read the file into memory and clear its temporary directory. Only
then open the window's native Save dialog. Canceling creates no user file.
A confirmed export creates a new file exclusively. Choose a new name if a
file already exists. The shell rechecks the window, origin and destination
before writing. Interrupted exports from exited processes are cleaned at
startup. Windows relies on the profile's per-user access permissions.

To qualify generated shells, cancel one real download and save a second.
Check for exactly one dialog per gesture, no default download or stale
temporary copy, and a successful preview and restore in a separate
workspace. Verify that unrelated files and the original work survive.

Include a Linux run with the ordinary 0022 umask. Chromium may write a 0644
file inside the private 0700 staging directory. The shell checks ownership,
link count, size and file identity and narrows access on the verified open
descriptor before reading. Reject an exposed directory or an aliased file.
Run the original installation under the same umask when testing upgrades
so legacy lock permissions are part of the test.

### auth/ - Authentication

Secure authentication with magic links, explicit LPBS desktop linking, and
lease-only durable entitlement storage.

**Key Features:**
- Magic link authentication (opens browser for login)
- Website access/refresh tokens remain process-memory compatibility state
- Signed entitlement leases are the only durable auth artifact
- Explicit scoped desktop-link redemption uses a verified local identity proof
- CSRF protection with state validation
- Protocol URL handling for custom schemes

**Public API:**
```typescript
import { createAuthManager, IAuthManager } from './auth';

const auth = createAuthManager({
  storage: authStorage,
  safeStorage: electron.safeStorage,
  http: httpClient,
  shell: electron.shell,
  timer: timerImpl,
  uuid: uuidGenerator,
  config: { protocol: 'myapp', lpbsUrl: 'https://...' },
  onAuthChange: (event) => { /* handle auth state */ },
});

await auth.signIn();           // Initiate compatibility website sign-in
await auth.connectDesktop({    // Explicit LPBS-to-local link
  installationId: 'install-1',
  resource: 'my-scenario',
  audience: 'scenario:my-scenario',
  scopes: ['my-scenario:use'],
});
const lease = await auth.getEntitlementLease();
await auth.signOut();
```

**Testing Seams:** `ISafeStorage`, `IAuthHttpClient`, `IShell`, `IAuthTimer`, `IUuidGenerator`

---

### bundle/ - Bundle Validation

Validates bundled deployment manifests for offline applications.

**Key Features:**
- Bundle manifest parsing and validation
- Platform-specific binary verification
- Health check configuration extraction
- Preflight validation support

**Public API:**
```typescript
import { validateBundleManifest, BundleManifest } from './bundle';

const result = validateBundleManifest({
  manifestPath: '/path/to/bundle.json',
  fs: fileSystem,
  path: pathUtils,
  platform: process.platform,
});

if (result.valid) {
  console.log('Services:', result.manifest.services);
}
```

**Testing Seams:** `IBundleFileSystem`, `IBundlePathUtils`, `IPlatformInfo`

---

### ipc/ - Inter-Process Communication

Type-safe communication between Electron main and renderer processes.

**Key Features:**
- Structured channel definitions (FILE, SYSTEM, APP, STORAGE, AUTH)
- Handler registration for all channels
- Request/response type safety
- Dialog integration (file save/open)

**Public API:**
```typescript
import { registerAllHandlers } from './ipc';
import { createRendererAuthority, protectRendererNavigation } from './ipc/renderer-authority';

// rendererURL is assigned by the shell from its selected runtime/static UI,
// before loading the page. Never derive it from a later navigation's URL.
const isTrustedRenderer = createRendererAuthority(() => mainWindow ? {
  sender: mainWindow.webContents,
  mainFrame: mainWindow.webContents.mainFrame,
  url: rendererURL,
} : null);

registerAllHandlers({
  ipcMain, isTrustedRenderer,
  storage: appStorage, authManager,
  dialog: electron.dialog, fs: fileSystem,
  getMainWindow: () => mainWindow,
  systemInfo: { platform: process.platform, arch: process.arch, version: appVersion },
});
protectRendererNavigation(mainWindow.webContents, rendererURL);
```

**Channels:**
| Channel | Direction | Purpose |
|---------|-----------|---------|
| `file:save` | Renderer → Main | Save file with native dialog |
| `file:open` | Renderer → Main | Open file with native dialog |
| `app:info` | Renderer → Main | Get app/platform info |
| `storage:read` | Renderer → Main | Read from app storage |
| `storage:write` | Renderer → Main | Write to app storage |
| `auth:status` | Renderer → Main | Get authentication status |

Privileged IPC accepts only the owned window's main frame at its declared
origin, including its exact port. Other loopback pages, other files and child
frames do not inherit that authority. Navigation and redirects outside the
owned renderer are prevented; external links open only in the system browser.

**Testing Seams:** `IIpcMain`, `IDialog`, `IFileFs`, `isTrustedRenderer`

---

### runtime/ - Bundled Runtime Management

Manages the bundled Go/Rust API binary for offline applications.

**Key Features:**
- Process spawning and lifecycle management
- Exit tracking with stderr capture
- HTTP client for control API (/readyz, /ports, /validate)
- Error pattern matching for crash detection

**Public API:**
```typescript
import { createRuntimeControlClient, RuntimeExitTracker } from './runtime';

const runtime = createRuntimeControlClient({
  baseUrl: 'http://localhost:18700',
  http: httpClient,
  timer: timerImpl,
});

const ready = await runtime.checkReady();
const ports = await runtime.getPorts();
const diagnostics = await runtime.getDiagnostics();

// Exit tracking
const tracker = new RuntimeExitTracker();
tracker.trackProcess(childProcess);
if (tracker.hasExitedUnexpectedly()) {
  console.error('Runtime crashed:', tracker.getExitInfo());
}
```

**Testing Seams:** `IRuntimeHttpClient`, `IProcessSpawner`, `IRuntimeFileSystem`, `ITimer`

#### Startup recovery and refusal invariants

- Acquire the single-instance lock before emitting packaged-launch markers or
  constructing startup UI. A refused duplicate quits without registering
  listeners, overwriting the trace, or running shutdown side effects.
- A startup failure owns one terminal transition. Cancellation, recovery
  reports, and repeated dialog actions cannot race a second relaunch or
  duplicate cleanup; the retry action adds `--disable-gpu` at most once.
- Arm the renderer deadline before invoking the loader, and propagate the
  failure directly to the startup owner. Do not call synchronous
  `webContents.stop()` on the stalled navigation before recovery.
- Emit bounded `[Desktop App] Startup checkpoint` lines with static stage/detail
  names and elapsed milliseconds. They distinguish navigation load begin/return,
  deadline armed/fired, failure handling, runtime/splash cleanup, and native
  prompt shown before window release; never include paths or user data.
- A failed startup that never became ready and has no live runtime or server
  child exits through Electron `app.exit(0)` after the prompt resolves and
  cleanup bookkeeping is logged; do not synchronously destroy a stalled hidden
  Chromium window before terminal quit. Queue `app.relaunch()` first for retry.
  Ready sessions and any live child keep the normal graceful `app.quit()` path.
- In-window splash recovery stays interactive; its retry action uses the same
  immediate failed-startup exit instead of blocking on hidden-window teardown.
  Preserve runtime shutdown and telemetry/auth cleanup before terminal exit;
  never quit before cleanup logs are emitted.
- Before a native startup recovery dialog, call `releasePresentation()` on the
  splash manager. It hides the splash, clears always-on-top and focusability,
  and ignores late show, ready and focus events. Show the dialog without a
  parent. Calling `app.focus()` here can reveal the splash again. Close the
  splash once after the user decides whether to retry or close.
- The splash manager removes only the IPC listeners it registered, attaches
  its close owner before loading, and cleans up once; creation failure destroys
  the window.
- Recovery under an emulated GPU can stall Chromium's GPU teardown after the
  splash closes. Treat that as an environment observation until reproduced on
  native Windows; do not mask it by extending launch timeouts or forcing exit.

#### Inherited stdio pipe guard

`main.ts` imports `./runtime/stdio-pipe-guard` as its first import so the guard
is installed before any other module can log or register startup handlers.
Explorer and detached Windows launches can inherit stdout/stderr handles with
no reader; writes then fail with `EPIPE: broken pipe, write`, which otherwise
reaches `console.log`/`console.error`, the `uncaughtException` dialog, or a later
stream error event.

- Ignore only `EPIPE` on `process.stdout` and `process.stderr`, for both
  synchronous throws from `write()` and asynchronous `error` events.
- Keep normal writes and all non-EPIPE failures unchanged; do not register an
  `uncaughtException` handler, swallow socket/file errors, or add a fallback
  log sink.
- Keep the guard import first in `main.ts`. Test with
  `npx vitest run runtime/__tests__/stdio-pipe-guard.test.ts`; the suite
  exercises closed real pipes in a child process and verifies that unguarded
  closed pipes still terminate normally.

---

### splash/ - Splash Screen Management

Use [the optional artwork contract](../DESKTOP_WRAPPER_GUIDE.md#optional-artwork) to customize launch and Windows setup in the scenario. The splash uses the packaged icon when no artwork is supplied. The shared page handles phase announcements, reduced motion, cancellation, bounded diagnostic output, copy feedback and recovery.

```typescript
import { app, BrowserWindow, clipboard, ipcMain } from 'electron'
import * as path from 'node:path'
import { createSplashManager, PHASE_MESSAGES } from './splash'

const splash = createSplashManager(BrowserWindow, app, ipcMain, path, clipboard)
await splash.create()
splash.updateStatus({ phase: 'loading-ui', message: PHASE_MESSAGES['loading-ui'] })
// Close on the main window's actual readiness event.
await splash.close()
// Before a native recovery dialog, release presentation first; close only
// after the dialog resolves.
// splash.releasePresentation()
```

Pass progress only when the operation can measure it. The default indicator shows activity. Startup phase messages come from `splash/types.ts`. The readiness checker and the main window own the actual transition to the app.

**Testing Seams:** `IWindowFactory`, `IPathResolver`, `IHttpClient`, `ITimer`, `IClipboard`, `IIpcMain`

---

### storage/ - App Data Storage

Sandboxed file storage for application data.

**Key Features:**
- OS-appropriate data directories
- Directory/file operations (read, write, delete, list)
- Storage statistics (size, file count)
- Text and binary file support

**Public API:**
```typescript
import { createAppStorage } from './storage';

const storage = createAppStorage({
  appName: 'my-app',
  fs: fileSystem,
  path: pathUtils,
});

await storage.ensureDir('config');
await storage.writeFile('config/settings.json', JSON.stringify(settings));
const data = await storage.readFile('config/settings.json');
const stats = await storage.getStats();
```

**Storage Locations:**
- **Linux:** `~/.config/<app-name>/`
- **macOS:** `~/Library/Application Support/<app-name>/`
- **Windows:** `%APPDATA%\<app-name>\`

**Testing Seams:** `IStorageFileSystem`, `IStoragePathUtils`

---

### telemetry/ - Deployment Analytics

Event recording and upload for deployment monitoring.

**Key Features:**
- JSONL event recording to user data directory
- Standard event types (app_start, server_ready, app_shutdown, etc.)
- Session tracking with unique IDs
- Telemetry upload with retry logic

**Public API:**
```typescript
import { createTelemetryRecorder, createTelemetryUploader } from './telemetry';

const recorder = createTelemetryRecorder({
  appName: 'my-app',
  fs: fileSystem,
  path: pathUtils,
});

await recorder.record({
  event: 'app_start',
  timestamp: new Date().toISOString(),
  session_id: sessionId,
  app_version: '1.0.0',
});

const uploader = createTelemetryUploader({
  endpoint: 'https://api.example.com/telemetry',
  http: httpClient,
});
await uploader.upload(recorder.getFilePath());
```

**Standard Events:**
| Event | Description |
|-------|-------------|
| `app_start` | Application launched |
| `server_ready` | Backend server reachable |
| `dependency_unreachable` | Connection to service failed |
| `app_ready` | Fully initialized and ready |
| `startup_error` | Error during startup |
| `app_shutdown` | Clean application exit |

**Testing Seams:** `IFileSystem`, `IHttpClient`, `IPathUtils`

---

### window-state/ - Window Persistence

Remembers window position, size, and state across restarts.

**Key Features:**
- State persistence to app data directory
- Multi-monitor support with display tracking
- Graceful handling of disconnected displays
- Validation and clamping to visible area

**Public API:**
```typescript
import { WindowStateManager, createWindowStateStorage, createDisplayProvider } from './window-state';

const storage = createWindowStateStorage(app, fs, path);
const displayProvider = createDisplayProvider(screen);

const manager = new WindowStateManager(
  { storage, displayProvider },
  { defaultWidth: 1200, defaultHeight: 800, minWidth: 400, minHeight: 300 }
);

const state = await manager.getInitialState();
const window = new BrowserWindow({ x: state.x, y: state.y, width: state.width, height: state.height });

manager.manage(window);

// After window.show():
if (manager.wasMaximized()) window.maximize();
if (manager.wasFullScreen()) window.setFullScreen(true);
```

**State Schema:**
```typescript
interface WindowState {
  x?: number;
  y?: number;
  width: number;
  height: number;
  isMaximized: boolean;
  isFullScreen: boolean;
  displayId?: number;
}
```

**Testing Seams:** `IStateStorage`, `IDisplayProvider`, `IManagedWindow`, `IFileSystem`

---

### test-utils/ - Testing Utilities

Shared mocks and helpers for unit testing.

**Exports:**
```typescript
import {
  // Electron mocks
  createMockBrowserWindow,
  createMockIpcMain,
  createMockApp,
  createMockDialog,
  createMockShell,
  createMockScreen,
  createMockSafeStorage,

  // Filesystem mocks
  createMockFs,
  createMockPath,

  // Async helpers
  waitFor,
  delay,
} from './test-utils';
```

---

## Template Variables

Variables replaced during generation (Mustache syntax):

### Application Identity
| Variable | Description | Example |
|----------|-------------|---------|
| `{{APP_NAME}}` | Technical name (lowercase) | `picker-wheel` |
| `{{APP_DISPLAY_NAME}}` | User-facing name | `Picker Wheel` |
| `{{VERSION}}` | Semantic version | `1.0.0` |
| `{{APP_ID}}` | Unique identifier | `com.vrooli.picker-wheel` |

### Server Configuration
| Variable | Description | Example |
|----------|-------------|---------|
| `{{DEPLOYMENT_MODE}}` | Connection strategy | `external-server` / `bundled` |
| `{{SERVER_TYPE}}` | UI loading method | `external` / `static` / `node` |
| `{{SERVER_PATH}}` | Server URL or path | `https://api.example.com` |
| `{{PORTS_CONFIG}}` | Port configuration JSON | `{"api":{"envVar":"API_PORT","port":18700}}` |

### Window Configuration
| Variable | Description | Default |
|----------|-------------|---------|
| `{{WINDOW_WIDTH}}` | Initial width | `1200` |
| `{{WINDOW_HEIGHT}}` | Initial height | `800` |
| `{{WINDOW_BACKGROUND}}` | Background color | `#ffffff` |

### Features (boolean)
| Variable | Description | Default |
|----------|-------------|---------|
| `{{ENABLE_SPLASH}}` | Show splash screen | `true` |
| `{{ENABLE_MENU}}` | Native menus | `true` |
| `{{ENABLE_SYSTEM_TRAY}}` | System tray icon | `false` |
| `{{ENABLE_DEV_TOOLS}}` | Developer tools | `false` |

---

## Integration Patterns

### Dependency Injection

All modules use factory functions with explicit dependencies:

```typescript
// Production
const storage = createAppStorage({ fs: require('fs'), path: require('path'), appName });
const auth = createAuthManager({ storage, safeStorage: electron.safeStorage, ... });

// Testing
const mockStorage = createMockStorage();
const auth = createAuthManager({ storage: mockStorage, safeStorage: mockSafeStorage, ... });
```

### Module Composition in main.ts

```typescript
// 1. Create foundational modules
const storage = createAppStorage(config);
const telemetry = createTelemetryRecorder(telemetryConfig);

// 2. Create modules with dependencies
const runtime = createRuntimeControlClient(runtimeConfig);
const auth = createAuthManager({ storage, ... });
const windowState = new WindowStateManager({ storage: stateStorage, displayProvider });

// 3. Register IPC handlers with all modules
registerAllHandlers({ ipcMain, isTrustedRenderer, storage, authManager: auth, ... });

// 4. Create windows with state
const state = await windowState.getInitialState();
mainWindow = new BrowserWindow({ ...state });
windowState.manage(mainWindow);
```

### Startup Sequence

```
App Launch
    ↓
WindowStateManager.getInitialState()
    ↓
SplashManager.create()
    ↓
TelemetryRecorder.record('app_start')
    ↓
RuntimeControlClient.spawn() [if bundled]
    ↓
checkServerReadiness()
    ↓
SplashManager.close()
    ↓
MainWindow.show()
    ↓
TelemetryRecorder.record('app_ready')
```

---

## Development

### Running Tests

Run the template tests from this directory in a complete checkout. The
update contract uses the landing page delivery producer. The generator
excludes these development dependencies and the root lockfile when it
renders an app. Each generated app has a separate dependency lock.

```bash
npm ci --ignore-scripts
npx --no-install vitest run
npx --no-install vitest run runtime/__tests__/installed-app-export.test.ts
npx --no-install vitest run --coverage
```

### Building

Use the following commands from the generated Electron project.

```bash
# Development build
npm run build

# Production build for current platform
npm run dist

# Platform-specific builds
npm run dist:win
npm run dist:mac
npm run dist:linux
```

---

## Related Documentation

- [DOC: docs/concepts/ARCHITECTURE.md] - System architecture diagrams
- [DOC: docs/internal/SEAMS.md] - Complete seam documentation
- [DOC: docs/concepts/GLOSSARY.md] - Term definitions
- [DOC: docs/guides/desktop-integration.md] - Feature cookbook
