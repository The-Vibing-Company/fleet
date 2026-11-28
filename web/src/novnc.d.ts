declare module '@novnc/novnc' {
  export default class RFB {
    constructor(target: HTMLElement, url: string, options?: { credentials?: { password?: string } });
    scaleViewport: boolean;
    resizeSession: boolean;
    viewOnly: boolean;
    addEventListener(type: string, listener: (e: CustomEvent) => void): void;
    disconnect(): void;
    sendCtrlAltDel(): void;
  }
}
