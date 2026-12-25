// Installed alongside the bridge's speech and admission modules by Wails.
import { registerOwner, send } from './web-owner.js';
import { createSpeechRoutes } from './speech.js';

export const name = 'dsh-go-speech';
const root = '/dsh-go/v1/speech';

export function apply(ctx) {
  ctx.inject(['webServer'], web => {
    const routes = createSpeechRoutes(web, { send });
    web.effect(() => () => routes.dispose(), 'dsh-go-speech: requests');
    for (const path of [root, root + '/tts', root + '/asr']) {
      registerOwner(web, path, (req, res) => routes.handle(req, res, path));
    }
  });
}
