//go:build android && cgo

#include <jni.h>
#include <pthread.h>
#include <string.h>
#include <stdlib.h>

// Both APKs bind documents and widgets. Cache each class from the Java
// caller, since Go worker threads use the bootstrap class loader.
static pthread_mutex_t lock = PTHREAD_MUTEX_INITIALIZER;
static JavaVM *vm;
static jclass bridge, documents, widget, shortcuts, chat_alerts, pet, replay;
static char *cache;

static void bind_class(JNIEnv *env, jclass clazz, jclass *target) {
    pthread_mutex_lock(&lock);
    if (!*target && (vm || (*env)->GetJavaVM(env, &vm) == JNI_OK)) {
        *target = (*env)->NewGlobalRef(env, clazz);
    }
    pthread_mutex_unlock(&lock);
}

JNIEXPORT void JNICALL Java_com_wails_app_RuntimeBridge_bind(JNIEnv *env, jclass clazz) {
    bind_class(env, clazz, &bridge);
}

JNIEXPORT void JNICALL Java_com_wails_app_PetOverlay_bind(JNIEnv *env, jclass clazz) {
    bind_class(env, clazz, &pet);
}

JNIEXPORT void JNICALL Java_com_wails_app_CompanionWidget_bind(JNIEnv *env, jclass clazz) {
    bind_class(env, clazz, &widget);
}

JNIEXPORT void JNICALL Java_com_wails_app_HomeShortcuts_bind(JNIEnv *env, jclass clazz) {
    bind_class(env, clazz, &shortcuts);
}

JNIEXPORT void JNICALL Java_com_wails_app_ChatAlerts_bind(JNIEnv *env, jclass clazz) {
    bind_class(env, clazz, &chat_alerts);
}

JNIEXPORT void JNICALL Java_com_wails_app_DocumentExport_bind(JNIEnv *env, jclass clazz, jstring dir) {
    pthread_mutex_lock(&lock);
    if (!cache) {
        const char *path = (*env)->GetStringUTFChars(env, dir, NULL);
        if (path) {
            cache = strdup(path);
            (*env)->ReleaseStringUTFChars(env, dir, path);
        }
    }
    pthread_mutex_unlock(&lock);
    bind_class(env, clazz, &documents);
}

static int bound(jclass *target) {
    pthread_mutex_lock(&lock);
    int available = *target != NULL;
    pthread_mutex_unlock(&lock);
    return available;
}

int dsh_mobile_available(void) { return bound(&bridge); }

static JNIEnv *attach(int *detach) {
    JNIEnv *env = NULL;
    jint status = (*vm)->GetEnv(vm, (void **)&env, JNI_VERSION_1_6);
    *detach = status == JNI_EDETACHED;
    if (status == JNI_EDETACHED) {
        if ((*vm)->AttachCurrentThread(vm, &env, NULL) != JNI_OK) return NULL;
    } else if (status != JNI_OK) {
        return NULL;
    }
    return env;
}

char *dsh_mobile_command(const char *action) {
    if (!dsh_mobile_available()) return NULL;
    int detach;
    JNIEnv *env = attach(&detach);
    if (!env) return NULL;
    char *reply = NULL;
    if ((*env)->PushLocalFrame(env, 4) == JNI_OK) {
        jmethodID method = (*env)->GetStaticMethodID(env, bridge, "command", "(Ljava/lang/String;)Ljava/lang/String;");
        jstring arg = method ? (*env)->NewStringUTF(env, action) : NULL;
        jstring data = arg ? (*env)->CallStaticObjectMethod(env, bridge, method, arg) : NULL;
        if (!(*env)->ExceptionCheck(env) && data) {
            const char *text = (*env)->GetStringUTFChars(env, data, NULL);
            if (text) {
                reply = strdup(text);
                (*env)->ReleaseStringUTFChars(env, data, text);
            }
        }
        (*env)->PopLocalFrame(env, NULL);
    }
    if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
    if (detach) (*vm)->DetachCurrentThread(vm);
    return reply;
}

int dsh_update_widget(const char *activity, long long remaining_ms) {
    if (!bound(&widget)) return 0;
    int detach;
    JNIEnv *env = attach(&detach);
    if (!env) return 0;
    jboolean saved = JNI_FALSE;
    if ((*env)->PushLocalFrame(env, 2) == JNI_OK) {
        jmethodID update = (*env)->GetStaticMethodID(env, widget, "update", "(Ljava/lang/String;J)Z");
        jstring name = update ? (*env)->NewStringUTF(env, activity) : NULL;
        if (name) saved = (*env)->CallStaticBooleanMethod(env, widget, update, name, (jlong)remaining_ms);
        (*env)->PopLocalFrame(env, NULL);
    }
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionClear(env);
        saved = JNI_FALSE;
    }
    if (detach) (*vm)->DetachCurrentThread(vm);
    return saved == JNI_TRUE;
}

int dsh_publish_shortcuts(const unsigned char *data, int size) {
    if (!bound(&shortcuts)) return 0;
    int detach;
    JNIEnv *env = attach(&detach);
    if (!env) return 0;
    jboolean saved = JNI_FALSE;
    if ((*env)->PushLocalFrame(env, 1) == JNI_OK) {
        jmethodID publish = (*env)->GetStaticMethodID(env, shortcuts, "publish", "([B)Z");
        jbyteArray bytes = publish ? (*env)->NewByteArray(env, size) : NULL;
        if (bytes) {
            (*env)->SetByteArrayRegion(env, bytes, 0, size, (const jbyte *)data);
            if (!(*env)->ExceptionCheck(env)) {
                saved = (*env)->CallStaticBooleanMethod(env, shortcuts, publish, bytes);
            }
        }
        (*env)->PopLocalFrame(env, NULL);
    }
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionClear(env);
        saved = JNI_FALSE;
    }
    if (detach) (*vm)->DetachCurrentThread(vm);
    return saved == JNI_TRUE;
}

extern void dsh_chat_alert_click(const char *key);

JNIEXPORT void JNICALL Java_com_wails_app_ChatAlerts_clicked(JNIEnv *env, jclass clazz, jstring key) {
    const char *text = (*env)->GetStringUTFChars(env, key, NULL);
    if (!text) return;
    dsh_chat_alert_click(text);
    (*env)->ReleaseStringUTFChars(env, key, text);
}

// Only ASCII verbs, opaque keys and status codes cross this boundary.
char *dsh_chat_alert(const char *action, const char *key, int option) {
    if (!bound(&chat_alerts)) return NULL;
    int detach;
    JNIEnv *env = attach(&detach);
    if (!env) return NULL;
    char *state = NULL;
    if ((*env)->PushLocalFrame(env, 3) == JNI_OK) {
        jmethodID command = (*env)->GetStaticMethodID(env, chat_alerts, "command",
                "(Ljava/lang/String;Ljava/lang/String;Z)Ljava/lang/String;");
        jstring op = command ? (*env)->NewStringUTF(env, action) : NULL;
        jstring tag = op ? (*env)->NewStringUTF(env, key) : NULL;
        jstring reply = tag ? (*env)->CallStaticObjectMethod(env, chat_alerts, command, op, tag, (jboolean)option) : NULL;
        if (!(*env)->ExceptionCheck(env) && reply) {
            const char *text = (*env)->GetStringUTFChars(env, reply, NULL);
            if (text) {
                state = strdup(text);
                (*env)->ReleaseStringUTFChars(env, reply, text);
            }
        }
        (*env)->PopLocalFrame(env, NULL);
    }
    if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
    if (detach) (*vm)->DetachCurrentThread(vm);
    return state;
}

extern void dsh_save_complete(int status);

JNIEXPORT void JNICALL Java_com_wails_app_DocumentExport_complete(JNIEnv *env, jclass clazz, jint status) {
    dsh_save_complete(status);
}

char *dsh_export_cache(void) {
    pthread_mutex_lock(&lock);
    char *result = cache ? strdup(cache) : NULL;
    pthread_mutex_unlock(&lock);
    return result;
}

int dsh_save_document(const char *path) {
    if (!bound(&documents)) return 0;
    int detach;
    JNIEnv *env = attach(&detach);
    if (!env) return 0;
    jboolean started = JNI_FALSE;
    if ((*env)->PushLocalFrame(env, 3) == JNI_OK) {
        // The chosen filename may contain supplementary Unicode characters.
        jmethodID save = (*env)->GetStaticMethodID(env, documents, "save", "([B)Z");
        jsize size = (jsize)strlen(path);
        jbyteArray data = save ? (*env)->NewByteArray(env, size) : NULL;
        if (data) {
            (*env)->SetByteArrayRegion(env, data, 0, size, (const jbyte *)path);
            if (!(*env)->ExceptionCheck(env))
                started = (*env)->CallStaticBooleanMethod(env, documents, save, data);
        }
        (*env)->PopLocalFrame(env, NULL);
    }
    if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
    if (detach) (*vm)->DetachCurrentThread(vm);
    return started;
}

char *dsh_pet_control(const char *action, const char *layout, const unsigned char *sheet, int size) {
    if (!bound(&pet)) return NULL;
    int detach;
    JNIEnv *env = attach(&detach);
    if (!env) return NULL;
    char *reply = NULL;
    if ((*env)->PushLocalFrame(env, 5) == JNI_OK) {
        jmethodID control = (*env)->GetStaticMethodID(env, pet, "control",
            "(Ljava/lang/String;Ljava/lang/String;[B)Ljava/lang/String;");
        jstring cmd = control ? (*env)->NewStringUTF(env, action) : NULL;
        jstring animation = cmd ? (*env)->NewStringUTF(env, layout) : NULL;
        jbyteArray bytes = animation ? (*env)->NewByteArray(env, size) : NULL;
        if (size && bytes) (*env)->SetByteArrayRegion(env, bytes, 0, size, (const jbyte *)sheet);
        if (bytes && !(*env)->ExceptionCheck(env)) {
            jstring data = (*env)->CallStaticObjectMethod(env, pet, control, cmd, animation, bytes);
            if (!(*env)->ExceptionCheck(env) && data) {
                const char *text = (*env)->GetStringUTFChars(env, data, NULL);
                if (text) {
                    reply = strdup(text);
                    (*env)->ReleaseStringUTFChars(env, data, text);
                }
            }
        }
        (*env)->PopLocalFrame(env, NULL);
    }
    if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
    if (detach) (*vm)->DetachCurrentThread(vm);
    return reply;
}

extern void dsh_replay_notice(const char *id, int withdraw);
extern void dsh_replay_leave(void);

JNIEXPORT void JNICALL Java_com_wails_app_ReplayIntake_pageGone(JNIEnv *env, jclass clazz) {
    dsh_replay_leave();
}

JNIEXPORT void JNICALL Java_com_wails_app_ReplayIntake_notice(JNIEnv *env, jclass clazz,
                                                              jstring id, jboolean withdraw) {
    bind_class(env, clazz, &replay);
    const char *uuid = (*env)->GetStringUTFChars(env, id, NULL);
    if (!uuid) return;
    dsh_replay_notice(uuid, withdraw);
    (*env)->ReleaseStringUTFChars(env, id, uuid);
}

// Only the native UUID is text. The document may contain arbitrary bytes,
// including embedded NULs, invalid UTF-8 and supplementary Unicode.
int dsh_resolve_replay(const char *id, int accept, unsigned char **out, int limit) {
    if (!bound(&replay)) return -1;
    int detach;
    JNIEnv *env = attach(&detach);
    if (!env) return -1;
    int size = -1;
    if ((*env)->PushLocalFrame(env, 3) == JNI_OK) {
        jmethodID resolve = (*env)->GetStaticMethodID(env, replay, "resolve", "(Ljava/lang/String;Z)[B");
        jstring uuid = resolve ? (*env)->NewStringUTF(env, id) : NULL;
        jbyteArray data = uuid ? (*env)->CallStaticObjectMethod(env, replay, resolve, uuid, accept) : NULL;
        if (!(*env)->ExceptionCheck(env)) {
            if (!data) size = 0;
            else {
                jsize length = (*env)->GetArrayLength(env, data);
                if (length > 0 && length <= limit && (*out = malloc(length))) {
                    (*env)->GetByteArrayRegion(env, data, 0, length, (jbyte *)*out);
                    if (!(*env)->ExceptionCheck(env)) size = length;
                }
            }
        }
        (*env)->PopLocalFrame(env, NULL);
    }
    if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
    if (detach) (*vm)->DetachCurrentThread(vm);
    return size;
}
