declare module "@novnc/novnc" {
  export default class RFB {
    constructor(target: HTMLElement, url: string, options: { shared: boolean; wsProtocols: string[] });
    scaleViewport: boolean;
    background: string;
    addEventListener(type: "credentialsrequired", callback: (event: CustomEvent<{ types: string[] }>) => void): void;
    addEventListener(type: "securityfailure", callback: (event: CustomEvent<{ status: number; reason?: string }>) => void): void;
    addEventListener(type: "connect" | "disconnect", callback: () => void): void;
    sendCredentials(credentials: { username: string; password: string }): void;
    sendKey(keysym: number): void;
    focus(): void;
    disconnect(): void;
  }
}
