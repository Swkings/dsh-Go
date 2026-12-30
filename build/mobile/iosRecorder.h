#import "../../app/ios/Runner/DshAudioSafe.h"

void dsh_record_reply(uintptr_t ticket, const char *error, int length, const void *wave);
void dsh_speech_reply(uintptr_t ticket, const char *error);
void dsh_dictation_reply(uintptr_t ticket, int kind, const char *value);
void dsh_chat_alert_reply(uintptr_t ticket, const char *state);
void dsh_chat_alert_click(const char *key);
void dsh_voice_call_event(const char *event);
