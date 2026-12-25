//go:build android && cgo

#include <jni.h>
#include <pthread.h>
#include <string.h>

// Only the engine APK binds the application class. Cache it from the Java
// caller, since Go worker threads use the bootstrap class loader.
static pthread_mutex_t lock = PTHREAD_MUTEX_INITIALIZER;
static JavaVM *vm;
static jclass bridge, documents;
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
