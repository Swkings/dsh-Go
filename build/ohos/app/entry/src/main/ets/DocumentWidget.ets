import type common from '@ohos.app.ability.common';
import type { WidgetValue, WidgetValues } from './companion/CompanionWidgetData';
import { CompanionWidgetStore } from './companion/CompanionWidgetStore';
import { publishCompanionWidgets } from './companion/CompanionWidgetForms';

interface ActivityUpdate {
  activity: string;
  remainingMs: number;
}

export class DocumentWidget {
  private app: common.ApplicationContext;

  constructor(app: common.ApplicationContext) {
    this.app = app;
  }

  async update(value: string): Promise<boolean> {
    const update = JSON.parse(value) as ActivityUpdate;
    if (Object.keys(update).length !== 2 || !['snack', 'play', 'rest', 'idle'].includes(update.activity) ||
      !Number.isSafeInteger(update.remainingMs) || update.remainingMs < 0) return false;
    const until = Date.now() + update.remainingMs;
    if (!Number.isSafeInteger(until)) return false;
    const status = this.app.resourceManager.getStringByNameSync('companion_widget_status_' + update.activity);
    // The shared store merges patches. Never carry an old name, chat line or
    // inferred bond forward. The card's own resources supply its idle defaults.
    const patch = new Map<string, WidgetValue>([
      ['activity', update.activity], ['status', status], ['untilMs', until],
      ['name', null], ['line', null], ['saidAt', null], ['bond', null],
      ['statusWaiting', null], ['statusAsleep', null]
    ]);
    return CompanionWidgetStore.at(this.app.filesDir).transact(patch, (values: WidgetValues): Promise<void> =>
      publishCompanionWidgets(this.app.applicationInfo.name, values));
  }
}
