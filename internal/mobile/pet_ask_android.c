//go:build android && cgo

#include <jni.h>
#include <stdlib.h>
#include <string.h>

extern char *dsh_pet_exchange(char *, int);

// Standard UTF-8 byte arrays preserve supplementary characters across JNI.
// Release the Java data before entering Go, which may await a Host response.
JNIEXPORT jbyteArray JNICALL Java_com_wails_app_PetAsk_exchange(
        JNIEnv *env, jclass clazz, jbyteArray request) {
    if (!request) return NULL;
    jsize length = (*env)->GetArrayLength(env, request);
    if (!length) return NULL;
    char *input = malloc(length);
    if (!input) return NULL;
    (*env)->GetByteArrayRegion(env, request, 0, length, (jbyte *)input);
    if ((*env)->ExceptionCheck(env)) {
        free(input);
        return NULL;
    }
    char *result = dsh_pet_exchange(input, length);
    free(input);
    if (!result) return NULL;
    jsize size = (jsize)strlen(result);
    jbyteArray reply = (*env)->NewByteArray(env, size);
    if (reply) (*env)->SetByteArrayRegion(env, reply, 0, size, (jbyte *)result);
    free(result);
    return reply;
}
