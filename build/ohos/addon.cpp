#include "libdsh_binding.h"
#ifdef DSH_NODE_TEST
#include <node_api.h>
#else
#include <napi/native_api.h>
#endif
#include <memory>
#include <string>

namespace {

struct Channel {
  uintptr_t id = 0;
  napi_threadsafe_function listener = nullptr;
  napi_threadsafe_function native = nullptr;

  void Close() {
    // dsh_close clears the Go sink under its callback lock before we
    // release the N-API function. It also cancels pending RPCs.
    if (id) dsh_close(id);
    id = 0;
    if (listener) napi_release_threadsafe_function(listener, napi_tsfn_abort);
    listener = nullptr;
    if (native) napi_release_threadsafe_function(native, napi_tsfn_abort);
    native = nullptr;
  }

  ~Channel() { Close(); }
};

void Receive(napi_env env, napi_value jsCallback, void*, void* data) {
  std::unique_ptr<std::string> message(static_cast<std::string*>(data));
  if (!env || !jsCallback) return;
  napi_value raw, receiver;
  if (napi_create_string_utf8(env, message->data(), message->size(), &raw) != napi_ok ||
      napi_get_undefined(env, &receiver) != napi_ok) return;
  napi_call_function(env, receiver, jsCallback, 1, &raw, nullptr);
}

void Notify(void* listener, const char* bytes, size_t length) {
  // Go owns the source only for this call. No N-API value can cross
  // from the worker thread to ArkTS, only the copied bytes.
  auto message = std::make_unique<std::string>(bytes, length);
  auto fn = static_cast<napi_threadsafe_function>(listener);
  if (napi_call_threadsafe_function(fn, message.get(), napi_tsfn_nonblocking) == napi_ok)
    message.release();
}

Channel* Unwrap(napi_env env, napi_callback_info info, size_t* count, napi_value* args) {
  napi_value self;
  void* pointer = nullptr;
  if (napi_get_cb_info(env, info, count, args, &self, nullptr) != napi_ok ||
      napi_unwrap(env, self, &pointer) != napi_ok) return nullptr;
  return static_cast<Channel*>(pointer);
}

template <bool Native>
napi_value Send(napi_env env, napi_callback_info info) {
  napi_value raw, result;
  size_t argc = 1, size = 0;
  auto* channel = Unwrap(env, info, &argc, &raw);
  bool accepted = false;
  if (channel && channel->id && argc == 1 &&
      napi_get_value_string_utf8(env, raw, nullptr, 0, &size) == napi_ok) {
    std::string message(size, '\0');
    if (napi_get_value_string_utf8(env, raw, message.data(), size + 1, &size) == napi_ok)
      accepted = (Native ? dsh_complete : dsh_send)(channel->id, message.data(), size) != 0;
  }
  napi_get_boolean(env, accepted, &result);
  return result;
}

napi_value Close(napi_env env, napi_callback_info info) {
  size_t argc = 0;
  if (auto* channel = Unwrap(env, info, &argc, nullptr)) channel->Close();
  napi_value result;
  napi_get_undefined(env, &result);
  return result;
}

void Finalize(napi_env, void* data, void*) { delete static_cast<Channel*>(data); }

napi_value Open(napi_env env, napi_callback_info info) {
  napi_value callbacks[3], resource, instance;
  size_t argc = 3;
  bool hasEngine = false;
  napi_valuetype type;
  auto channel = std::make_unique<Channel>();
  if (napi_get_cb_info(env, info, &argc, callbacks, nullptr, nullptr) != napi_ok ||
      argc < 1 || argc > 3 || napi_typeof(env, callbacks[0], &type) != napi_ok || type != napi_function ||
      (argc >= 2 && (napi_typeof(env, callbacks[1], &type) != napi_ok || type != napi_function)) ||
      (argc == 3 && napi_get_value_bool(env, callbacks[2], &hasEngine) != napi_ok)) {
    napi_throw_type_error(env, nullptr, "ohos/listener");
    return nullptr;
  }
  napi_property_descriptor methods[] = {
    {"complete", nullptr, Send<true>, nullptr, nullptr, nullptr, napi_default, nullptr},
    {"send", nullptr, Send<false>, nullptr, nullptr, nullptr, napi_default, nullptr},
    {"close", nullptr, Close, nullptr, nullptr, nullptr, napi_default, nullptr}
  };
  if (napi_create_string_utf8(env, "DSH bindings", NAPI_AUTO_LENGTH, &resource) != napi_ok ||
      napi_create_threadsafe_function(env, callbacks[0], nullptr, resource, 0, 1, nullptr, nullptr,
                                      nullptr, Receive, &channel->listener) != napi_ok ||
      (argc >= 2 && napi_create_threadsafe_function(env, callbacks[1], nullptr, resource, 0, 1, nullptr, nullptr,
                                                   nullptr, Receive, &channel->native) != napi_ok) ||
      !(channel->id = dsh_open(Notify, channel->listener, channel->native, argc == 2 || hasEngine)) ||
      napi_create_object(env, &instance) != napi_ok ||
      napi_define_properties(env, instance, 3, methods) != napi_ok ||
      napi_wrap(env, instance, channel.get(), Finalize, nullptr, nullptr) != napi_ok) {
    napi_throw_error(env, nullptr, "ohos/open");
    return nullptr;
  }
  channel.release();
  return instance;
}

napi_value Initialize(napi_env env, napi_value exports) {
  napi_property_descriptor method = {"open", nullptr, Open, nullptr, nullptr, nullptr, napi_default, nullptr};
  if (napi_define_properties(env, exports, 1, &method) != napi_ok) return nullptr;
  return exports;
}
}  // namespace

#ifdef DSH_NODE_TEST
NAPI_MODULE(dsh_ark, Initialize)
#else
static napi_module module = {1, 0, nullptr, Initialize, "dsh_ark", nullptr, {nullptr, nullptr, nullptr, nullptr}};
__attribute__((constructor)) static void Register() { napi_module_register(&module); }
#endif
