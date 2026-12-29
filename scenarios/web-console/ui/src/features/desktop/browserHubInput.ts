import { type PopupCommand } from "../../../../../device-control/extension-client/availability";
import { boundedRemoteTextInput, type BrowserSurfaceInput } from "./remoteSurface";
import type { BrowserInputFrame } from "./BrowserPane";

/** Typed payload accepted inside Device Control Hub's `recording_input` envelope. */
export type BrowserHubInput =
  | { type: "history"; operation: import("./ManagedBrowserNavigation").BrowserHistoryOperation | "list" | "traverse"; entryId?: string }
  | (PopupCommand & { type: "extension-action"; extension_id: string })
  | { type: "navigate"; url: string }
  | { type: "keyboard"; text: string }
  | { type: "keyboard"; key: string; modifiers?: string[] }
  | { type: "pointer"; action: "move" | "down" | "up" | "click"; button: "left" | "middle" | "right"; x: number; y: number; modifiers?: string[] }
  | { type: "pointer"; action: "drag"; button: "left"; x: number; y: number; x2: number; y2: number }
  | { type: "wheel"; x: number; y: number; delta_x: number; delta_y: number };

export type BrowserHubInputWithID = BrowserHubInput & { input_id?: string; expected_viewport_width?: number; expected_viewport_height?: number; expected_input_source?: string };

export interface BrowserHubRecordingInput {
  type: "recording_input";
  session_id: string;
  input: BrowserHubInputWithID;
}

export interface BrowserHubInputSocket {
  readyState: number;
  send(data: string): void;
}

export type BrowserPaneInputHandler = (
  input: BrowserSurfaceInput,
  order: number,
  lease: { receipt: string; epoch: bigint },
) => Promise<void>;

/**
 * Convert the presentation DTO into the existing Device Control Hub event contract.
 * Keyboard press/release is atomic in the Device Control driver, so key-up never emits a
 * second event. The cookie-backed Hub authorizes the session and role.
 */
export function toBrowserHubRecordingInput(sessionId: string, surfaceInput: BrowserSurfaceInput): BrowserHubRecordingInput | undefined {
  if (!sessionId.trim()) return undefined;
  let input: BrowserHubInput;
  switch (surfaceInput.type) {
    case "history":
      input = { type: "history", operation: surfaceInput.operation, ...(surfaceInput.operation === "traverse" && { entryId: surfaceInput.entryId }) };
      break;
    case "extension-action":
      {
        const { receive: _receive, ...command } = surfaceInput;
        input = command;
      }
      break;
    case "navigate":
      input = { type: "navigate", url: surfaceInput.url };
      break;
    case "text":
      input = { type: "keyboard", text: boundedRemoteTextInput(surfaceInput.text) };
      break;
    case "key":
      if (surfaceInput.phase === "up") return undefined;
      if (!surfaceInput.key || surfaceInput.key.length > 128) return undefined;
      input = { type: "keyboard", key: surfaceInput.key, modifiers: surfaceInput.modifiers };
      break;
    case "pointer":
      if (surfaceInput.phase === "drag") {
        const { x, y, x2, y2 } = surfaceInput;
        input = { type: "pointer", action: "drag", button: "left", x, y, x2, y2 };
        break;
      }
      input = {
        type: "pointer",
        action: surfaceInput.phase,
        button: surfaceInput.button,
        x: surfaceInput.x,
        y: surfaceInput.y,
        modifiers: surfaceInput.modifiers,
      };
      break;
    case "wheel":
      input = {
        type: "wheel",
        x: surfaceInput.x,
        y: surfaceInput.y,
        delta_x: surfaceInput.deltaX,
        delta_y: surfaceInput.deltaY,
      };
      break;
  }
  return { type: "recording_input", session_id: sessionId, input };
}

/** Send through a socket that the owner has already admitted with its role cookie. */
export function sendBrowserHubInput(socket: BrowserHubInputSocket, sessionId: string, surfaceInput: BrowserSurfaceInput): boolean {
  const encoded = encodeBrowserHubInput(sessionId, surfaceInput);
  if (!encoded || socket.readyState !== 1) return false;
  socket.send(encoded);
  return true;
}

/** Encode one bounded input with the source of the frame used to compose it. */
export function encodeBrowserHubInput(sessionId: string, surfaceInput: BrowserSurfaceInput, inputID?: string, frame?: BrowserInputFrame): string | undefined {
  if ((surfaceInput.type === "navigate" || surfaceInput.type === "history" || surfaceInput.type === "extension-action") && !inputID) return undefined;
  const message = toBrowserHubRecordingInput(sessionId, surfaceInput);
  if (!message) return undefined;
  if (inputID) message.input.input_id = inputID;
  if (frame?.inputSource) message.input.expected_input_source = frame.inputSource;
  const viewport = frame?.viewport;
  if (viewport && (message.input.type === "pointer" || message.input.type === "wheel")) {
    message.input.expected_viewport_width = viewport.width;
    message.input.expected_viewport_height = viewport.height;
  }
  return JSON.stringify(message);
}

/** Adapter for BrowserPane's ordered input callback over a cookie-admitted Hub socket. */
export function createBrowserHubInputHandler(socket: BrowserHubInputSocket, sessionId: string): BrowserPaneInputHandler {
  return async (surfaceInput, _order, _lease) => {
    if (!sendBrowserHubInput(socket, sessionId, surfaceInput)) {
      throw new Error("The owner-admitted Device Control browser stream is not open for this input.");
    }
  };
}
