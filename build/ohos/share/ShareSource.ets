import type Want from '@ohos.app.ability.Want';
import type { systemShare } from '@kit.ShareKit';
import type { ReadShare, TextRecord } from './DocumentShare';

export const readShare: ReadShare | null = async (want: Want): Promise<TextRecord[]> => {
  if (!canIUse('SystemCapability.Collaboration.SystemShare')) throw new Error('share/read');
  const kit: ESObject = await import('./HmsShareKit');
  const data: systemShare.SharedData = await kit.systemShare.getSharedData(want);
  const records: systemShare.SharedRecord[] = data.getRecords();
  if (!Array.isArray(records) || records.length > 500) throw new Error('share/read');
  return records.map((record: systemShare.SharedRecord): TextRecord => {
    return { utd: record.utd, content: record.content, title: record.title, uri: record.uri };
  });
};
