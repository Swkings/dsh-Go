#import "../../app/ios/Runner/DshAudioSafe.h"

void dsh_record_reply(uintptr_t ticket, const char *error, int length, const void *wave);
void dsh_speech_reply(uintptr_t ticket, const char *error);
