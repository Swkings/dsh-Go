import common from '@ohos.app.ability.common';
import { webview } from '@kit.ArkWeb';
import dsh from 'libdsh_ark.so';
import { engine } from '../Engine';
import type { Channel, EngineChannel } from 'libdsh_ark.so';
import { DocumentAlerts } from '../DocumentAlerts';
import { DocumentShare } from '../DocumentShare';
import { DraftChannel } from '../DraftChannel';
import { DocumentExport } from '../DocumentExport';
import { DocumentRecord } from '../DocumentRecord';
import { DocumentVoice } from '../DocumentVoice';
import { DocumentWidget } from '../DocumentWidget';
import { SecretVault } from '../SecretVault';
import { allowDocument, DocumentBridge, PROXY_PERMISSION, RETIRE_WINDOW } from '../DocumentBridge';

@Entry
@Component
struct Index {
  @State private unavailable: boolean = false;
  private context: common.UIAbilityContext = this.getUIContext().getHostContext() as common.UIAbilityContext;
  private controller: webview.WebviewController = new webview.WebviewController();
  private bridge: DocumentBridge = new DocumentBridge(
    (listener: (raw: string) => void): Channel =>
      engine === null ? new DraftChannel(new SecretVault(this.context.getApplicationContext().filesDir),
        (receive: (raw: string) => void, hasEngine: boolean): EngineChannel =>
          dsh.open(listener, receive, hasEngine), null, new DocumentExport(this.context),
        new DocumentRecord(this.context), new DocumentWidget(this.context.getApplicationContext()),
        new DocumentShare(listener), new DocumentAlerts(this.context)) :
        engine.open(this.context, listener),
    (): string => this.controller.getUrl(),
    (script: string): Promise<string> => this.controller.runJavaScript(script),
    (): void => { this.unavailable = true; },
    (send: (value: string) => void): Channel => new DocumentVoice(this.context, send));
  private retire = (): void => {
    this.bridge.dispose();
    try {
      this.controller.deleteJavaScriptRegister('dshBridge');
    } catch (_) {
      // The renderer may already have exited.
    }
  };

  aboutToAppear(): void {
    this.context.eventHub.on(RETIRE_WINDOW, this.retire);
  }

  aboutToDisappear(): void {
    this.context.eventHub.off(RETIRE_WINDOW, this.retire);
    this.retire();
  }

  build() {
    Column() {
      if (this.unavailable) {
        Text($r('app.string.bridge_unavailable'))
        Button($r('app.string.reload_discard_drafts'))
          .onClick((): void => this.controller.refresh())
      }
      Web({ src: $rawfile('web/index.html'), controller: this.controller })
        .javaScriptAccess(true)
        .domStorageAccess(true)
        .fileAccess(false)
        .blockNetwork(true)
        .multiWindowAccess(false)
        .javaScriptProxy({
          object: this.bridge,
          name: 'dshBridge',
          methodList: ['send'],
          controller: this.controller,
          permission: PROXY_PERMISSION
        })
        .onLoadIntercept((event: OnLoadInterceptEvent): boolean => {
          return !allowDocument(event.data.getRequestUrl(), event.data.isMainFrame());
        })
        .onPageBegin((event: OnPageBeginEvent): void => {
          this.unavailable = false;
          this.bridge.begin(event.url);
        })
        .onPageEnd((event: OnPageEndEvent): void => this.bridge.loaded(event.url))
        .onRenderExited((): void => this.bridge.reset())
        .width('100%')
        .layoutWeight(1)
    }
  }
}
