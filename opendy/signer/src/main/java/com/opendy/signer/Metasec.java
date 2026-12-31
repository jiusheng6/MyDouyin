package com.opendy.signer;

import com.github.unidbg.AndroidEmulator;
import com.github.unidbg.arm.backend.Backend;
import com.github.unidbg.linux.android.AndroidResolver;
import com.github.unidbg.linux.android.dvm.*;
import com.github.unidbg.linux.android.dvm.array.ByteArray;
import com.github.unidbg.linux.android.dvm.wrapper.DvmBoolean;
import com.github.unidbg.Module;
import com.github.unidbg.thread.ThreadDispatcher;

import java.io.File;
import java.lang.reflect.Field;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.TimeUnit;

/**
 * Runs a metasec libmetasec_ml.so (v04.10.05; default is Douyin's) in unidbg
 * and asks it to sign requests. Not safe for concurrent use: there is one CPU
 * context.
 *
 * Native entry point: ms.bd.c.w3.a(int op, int, long handle, String, Object).
 * The library calls back into Java through MS.b with the same signature.
 *
 * App identity defaults to Douyin and can be overridden with environment
 * variables (see SignerServer): SIGNER_PACKAGE, SIGNER_VERSION_NAME,
 * SIGNER_UPDATE_VERSION_CODE. Before each sign(url, body), syncIdentity(url)
 * parses device_id and iid from the URL query and calls OP_SET_DEVICE_ID /
 * OP_SET_INSTALL_ID on the native handle whenever they change, so the caller's
 * query parameters become the native SDK's device identity automatically.
 * Build props reported to native stay a Xiaomi 14 on Android 14 (23127PN0CC);
 * channel and advance info such as tk_key travel in the native config JSON.
 */
final class Metasec extends AbstractJni {
    static final String DEFAULT_PACKAGE = "com.ss.android.ugc.aweme";
    static final String DEFAULT_VERSION_NAME = "41.7.0";
    static final String DEFAULT_UPDATE_VERSION_CODE = "41070100";
    private static final String ENTRY = "a(IIJLjava/lang/String;Ljava/lang/Object;)Ljava/lang/Object;";
    private static final String CALLBACK = "->b(IIJLjava/lang/String;Ljava/lang/Object;)Ljava/lang/Object;";

    // w3.a opcodes, named after what ms.bd.c.u3 and MSManager use them for.
    private static final int OP_ATTACH_CONTEXT = 0x1000003;
    private static final int OP_INIT = 0x4000001;
    private static final int OP_GET_HANDLE = 0x4000002;
    private static final int OP_SET_DEVICE_ID = 0x2000002;
    private static final int OP_SET_INSTALL_ID = 0x2000003;
    private static final int OP_SIGN = 0x2000006;

    /** Workers finish setting up within one 5.5 s condition-variable timeout. */
    private static final long INIT_PUMP_MS = 8_000;
    private static final long SIGN_TIMEOUT_MS = 15_000;

    static final boolean TRACE = System.getenv("SIGNER_TRACE") != null;
    static final boolean TRACE_JNI = System.getenv("SIGNER_TRACE_JNI") != null;

    private final AndroidEmulator emulator;
    private final VM vm;
    private final Module module;
    private final DvmClass entry;
    private final String packageName;
    private final String versionName;
    private final String updateVersionCode;
    private final Map<String, String> preferences = new HashMap<>();
    private long handle;
    private String deviceId = "", installId = "";
    private boolean signing;

    Metasec(File library, String config) {
        this(library, config,
                env("SIGNER_PACKAGE", DEFAULT_PACKAGE),
                env("SIGNER_VERSION_NAME", DEFAULT_VERSION_NAME),
                env("SIGNER_UPDATE_VERSION_CODE", DEFAULT_UPDATE_VERSION_CODE));
    }

    Metasec(File library, String config, String packageName, String versionName, String updateVersionCode) {
        this.packageName = packageName;
        this.versionName = versionName;
        this.updateVersionCode = updateVersionCode;
        emulator = new MetasecEmulator(packageName);
        emulator.getSyscallHandler().setEnableThreadDispatcher(true);
        emulator.getMemory().setLibraryResolver(new AndroidResolver(23));
        vm = emulator.createDalvikVM();
        vm.setJni(this);

        DvmClass object = vm.resolveClass("java/lang/Object");
        entry = vm.resolveClass("ms/bd/c/w3", object);
        vm.resolveClass("com/bytedance/mobsec/metasec/ml/MS",
                vm.resolveClass("com/bytedance/mobsec/metasec/core/MS0", entry));
        vm.resolveClass("android/app/Application", vm.resolveClass("android/content/ContextWrapper",
                vm.resolveClass("android/content/Context", object)));

        DalvikModule loaded = vm.loadLibrary(library, false);
        module = loaded.getModule();
        ((MetasecEmulator) emulator).setModule(module);
        loaded.callJNI_OnLoad(emulator);

        call(OP_ATTACH_CONTEXT, 0, null, application());
        Object ok = call(OP_INIT, 0, new StringObject(vm, config), null);
        if (!Boolean.TRUE.equals(ok)) throw new IllegalStateException("SDK init returned " + ok);
        Object h = call(OP_GET_HANDLE, 0, null, null);
        if (!(h instanceof Long)) throw new IllegalStateException("SDK returned no handle: " + h);
        handle = (Long) h;
        runWorkers();
    }

    /** Signs url and body; the result maps header names to values. */
    Map<String, String> sign(String url, byte[] body) {
        Thread watchdog = stopAfter(SIGN_TIMEOUT_MS);
        signing = true;
        try {
            syncIdentity(url);
            Object result = call(OP_SIGN, handle, new StringObject(vm, url), new ByteArray(vm, body));
            return headers(result);
        } finally {
            signing = false;
            watchdog.interrupt();
        }
    }

    private void syncIdentity(String url) {
        String did = queryParam(url, "device_id"), iid = queryParam(url, "iid");
        if (!did.isEmpty() && !did.equals(deviceId)) {
            call(OP_SET_DEVICE_ID, handle, new StringObject(vm, did), application());
            deviceId = did;
        }
        if (!iid.isEmpty() && !iid.equals(installId)) {
            call(OP_SET_INSTALL_ID, handle, new StringObject(vm, iid), application());
            installId = iid;
        }
    }

    private Object call(int op, long h, DvmObject<?> str, DvmObject<?> arg) {
        DvmObject<?> result = entry.callStaticJniMethodObject(emulator, ENTRY, op, 0, h, str, arg);
        return result == null ? null : result.getValue();
    }

    private DvmObject<?> application() {
        return vm.resolveClass("android/app/Application").newObject(null);
    }

    /** The SDK returns a flat String[] of alternating names and values. */
    private static Map<String, String> headers(Object result) {
        Map<String, String> out = new LinkedHashMap<>();
        if (result instanceof DvmObject<?>[] items) {
            for (int i = 0; i + 1 < items.length; i += 2) {
                out.put(String.valueOf(items[i].getValue()), String.valueOf(items[i + 1].getValue()));
            }
        } else if (TRACE) {
            System.out.println("[sign] unexpected result " + result);
        }
        return out;
    }

    /**
     * Runs the SDK's worker threads until they park. unidbg leaves threads
     * cloned by a JNI call in a pending list until something schedules them.
     */
    @SuppressWarnings("unchecked")
    private void runWorkers() {
        ThreadDispatcher dispatcher = emulator.getThreadDispatcher();
        Thread watchdog = stopAfter(INIT_PUMP_MS);
        try {
            List<Object> pending = (List<Object>) field(dispatcher, "threadTaskList");
            List<Object> active = (List<Object>) field(dispatcher, "taskList");
            active.addAll(0, new ArrayList<>(pending));
            pending.clear();
            dispatcher.runThreads(INIT_PUMP_MS, TimeUnit.MILLISECONDS);
        } catch (ReflectiveOperationException e) {
            throw new IllegalStateException("unidbg changed its thread dispatcher", e);
        } finally {
            watchdog.interrupt();
        }
    }

    private static Object field(Object o, String name) throws ReflectiveOperationException {
        Field f = o.getClass().getDeclaredField(name);
        f.setAccessible(true);
        return f.get(o);
    }

    private Thread stopAfter(long millis) {
        Backend backend = emulator.getBackend();
        Thread t = new Thread(() -> {
            try {
                Thread.sleep(millis);
                backend.emu_stop();
            } catch (InterruptedException ignored) {
            }
        });
        t.setDaemon(true);
        t.start();
        return t;
    }

    private static String queryParam(String url, String key) {
        for (String kv : url.substring(url.indexOf('?') + 1).split("&")) {
            if (kv.startsWith(key + "=")) return kv.substring(key.length() + 1);
        }
        return "";
    }

    /** What ms.bd.c.w3.b answers in the App (dispatched by ms.bd.c.p3 and n3). */
    private DvmObject<?> callback(VaList args) {
        int op = args.getIntArg(0);
        DvmObject<?> str = args.getObjectArg(3), arg = args.getObjectArg(4);
        if (TRACE) System.out.printf("[callback] 0x%x %s%n", op, str == null ? null : str.getValue());
        DvmObject<?> out = callbackImpl(op, str, arg);
        if (TRACE_JNI && signing) {
            System.out.printf("[cb] 0x%x str=%s arg=%s -> %s%n", op, brief(str), brief(arg), brief(out));
        }
        return out;
    }

    private DvmObject<?> callbackImpl(int op, DvmObject<?> str, DvmObject<?> arg) {
        switch (op) {
            case 0x10001:
                return new StringObject(vm, versionName);
            case 0x10002:
                return new StringObject(vm, packageName);
            case 0x10003:
                return new StringObject(vm, "/data/user/0/" + packageName + "/files/.msdata");
            case 0x10008:
                return new StringObject(vm, updateVersionCode);
            case 0x20001: // event log; non-null means accepted
                return new StringObject(vm, "1");
            case 0x30004:
                return DvmBoolean.valueOf(vm, true);
            case 0x1000001:
                return new StringObject(vm, "/data/app/" + packageName + "/base.apk");
            case 0x1000022: { // SharedPreferences.getString
                String v = arg == null ? null : preferences.get(String.valueOf(arg.getValue()));
                return v == null ? null : new StringObject(vm, v);
            }
            case 0x2000001:
            case 0x2000002:
                return DvmBoolean.valueOf(vm, true);
            case 0x1000000e:
                return vm.resolveClass("java/lang/Long").newObject(2L);
            default: // 0x30001..0x30003 are the SDK's own uploads: never sent
                return null;
        }
    }

    @Override
    public DvmObject<?> callStaticObjectMethodV(BaseVM vm, DvmClass cls, String signature, VaList args) {
        if (signature.endsWith(CALLBACK)) return callback(args);
        DvmObject<?> out = callStaticObjectMethodImpl(vm, cls, signature, args);
        if (TRACE_JNI && signing) {
            System.out.printf("[jni static] %s -> %s%n", signature, brief(out));
        }
        return out;
    }

    private DvmObject<?> callStaticObjectMethodImpl(BaseVM vm, DvmClass cls, String signature, VaList args) {
        switch (signature) {
            case "java/lang/Integer->valueOf(I)Ljava/lang/Integer;":
                return vm.resolveClass("java/lang/Integer").newObject(args.getIntArg(0));
            case "java/lang/Long->valueOf(J)Ljava/lang/Long;":
                return vm.resolveClass("java/lang/Long").newObject(args.getLongArg(0));
            case "java/lang/Boolean->valueOf(Z)Ljava/lang/Boolean;":
                return DvmBoolean.valueOf(vm, args.getIntArg(0) != 0);
            case "java/lang/System->getProperty(Ljava/lang/String;)Ljava/lang/String;":
                return "http.agent".equals(args.getObjectArg(0).getValue())
                        ? new StringObject(vm, "Dalvik/2.1.0 (Linux; U; Android 14; 23127PN0CC Build/UKQ1.230804.001)") : null;
        }
        return orMissing(signature, null, () -> super.callStaticObjectMethodV(vm, cls, signature, args));
    }

    @Override
    public DvmObject<?> callObjectMethodV(BaseVM vm, DvmObject<?> o, String signature, VaList args) {
        if (signature.endsWith("->getPackageName()Ljava/lang/String;") && signature.startsWith("android/")) {
            return new StringObject(vm, packageName);
        }
        DvmObject<?> out = orMissing(signature, null, () -> super.callObjectMethodV(vm, o, signature, args));
        if (TRACE_JNI && signing) {
            System.out.printf("[jni obj] %s this=%s -> %s%n", signature, brief(o), brief(out));
        }
        return out;
    }

    static String env(String key, String fallback) {
        String v = System.getenv(key);
        return v == null || v.isEmpty() ? fallback : v;
    }

    @Override
    public DvmObject<?> newObjectV(BaseVM vm, DvmClass cls, String signature, VaList args) {
        try {
            return super.newObjectV(vm, cls, signature, args);
        } catch (UnsupportedOperationException e) {
            if (TRACE_JNI && signing) System.out.println("[newObjectV fallback] " + signature);
            return cls.newObject(null);
        }
    }

    @Override
    public boolean callBooleanMethodV(BaseVM vm, DvmObject<?> o, String signature, VaList args) {
        if ("java/lang/Boolean->booleanValue()Z".equals(signature)) return Boolean.TRUE.equals(o.getValue());
        if ("android/content/pm/PackageManager->hasSystemFeature(Ljava/lang/String;)Z".equals(signature)) {
            DvmObject<?> arg = args.getObjectArg(0);
            String feature = arg == null ? "" : String.valueOf(arg.getValue());
            return feature.startsWith("android.hardware.") && !feature.contains("tv") && !feature.contains("automotive");
        }
        boolean out = orMissing(signature, false, () -> super.callBooleanMethodV(vm, o, signature, args));
        if (TRACE_JNI && signing) System.out.printf("[jni bool] %s -> %s%n", signature, out);
        return out;
    }

    @Override
    public int callIntMethodV(BaseVM vm, DvmObject<?> o, String signature, VaList args) {
        if ("java/lang/Integer->intValue()I".equals(signature)) return (Integer) o.getValue();
        int out = orMissing(signature, 0, () -> super.callIntMethodV(vm, o, signature, args));
        if (TRACE_JNI && signing) System.out.printf("[jni int] %s -> %s%n", signature, out);
        return out;
    }

    @Override
    public long callLongMethodV(BaseVM vm, DvmObject<?> o, String signature, VaList args) {
        if ("java/lang/Long->longValue()J".equals(signature)) return (Long) o.getValue();
        return orMissing(signature, 0L, () -> super.callLongMethodV(vm, o, signature, args));
    }

    @Override
    public long callStaticLongMethodV(BaseVM vm, DvmClass cls, String signature, VaList args) {
        switch (signature) {
            case "java/lang/System->currentTimeMillis()J":
                return System.currentTimeMillis();
            case "java/lang/System->nanoTime()J":
                return System.nanoTime();
            case "android/os/SystemClock->elapsedRealtime()J":
            case "android/os/SystemClock->uptimeMillis()J":
                return 3_600_000L + System.nanoTime() / 1_000_000L;
        }
        return orMissing(signature, 0L, () -> super.callStaticLongMethodV(vm, cls, signature, args));
    }

    @Override
    public int callStaticIntMethodV(BaseVM vm, DvmClass cls, String signature, VaList args) {
        return orMissing(signature, 0, () -> super.callStaticIntMethodV(vm, cls, signature, args));
    }

    @Override
    public DvmObject<?> getStaticObjectField(BaseVM vm, DvmClass cls, String signature) {
        String build = switch (signature) {
            case "android/os/Build->MODEL:Ljava/lang/String;" -> "23127PN0CC";
            case "android/os/Build->BRAND:Ljava/lang/String;", "android/os/Build->MANUFACTURER:Ljava/lang/String;" -> "Xiaomi";
            case "android/os/Build->DEVICE:Ljava/lang/String;", "android/os/Build->PRODUCT:Ljava/lang/String;" -> "houji";
            case "android/os/Build->DISPLAY:Ljava/lang/String;" -> "UKQ1.230804.001";
            case "android/os/Build$VERSION->RELEASE:Ljava/lang/String;" -> "14";
            case "android/os/Build->ID:Ljava/lang/String;" -> "UKQ1.230804.001";
            case "android/os/Build->TYPE:Ljava/lang/String;" -> "user";
            case "android/os/Build->TAGS:Ljava/lang/String;" -> "release-keys";
            case "android/os/Build->HARDWARE:Ljava/lang/String;" -> "qcom";
            case "android/os/Build->BOARD:Ljava/lang/String;" -> "pineapple";
            case "android/os/Build->FINGERPRINT:Ljava/lang/String;" -> "Xiaomi/houji/houji:14/UKQ1.230804.001/V816.0.16.0.UMCCNXM:user/release-keys";
            case "android/os/Build$VERSION->INCREMENTAL:Ljava/lang/String;" -> "V816.0.16.0.UMCCNXM";
            case "android/os/Build$VERSION->SECURITY_PATCH:Ljava/lang/String;" -> "2024-10-01";
            case "android/content/pm/PackageManager->FEATURE_BLUETOOTH:Ljava/lang/String;" -> "android.hardware.bluetooth";
            case "android/content/pm/PackageManager->FEATURE_BLUETOOTH_LE:Ljava/lang/String;" -> "android.hardware.bluetooth_le";
            case "android/content/pm/PackageManager->FEATURE_LOCATION_GPS:Ljava/lang/String;" -> "android.hardware.location.gps";
            case "android/content/pm/PackageManager->FEATURE_NFC:Ljava/lang/String;" -> "android.hardware.nfc";
            case "android/content/pm/PackageManager->FEATURE_TELEPHONY:Ljava/lang/String;" -> "android.hardware.telephony";
            default -> null;
        };
        if (build != null) return new StringObject(vm, build);
        return orMissing(signature, null, () -> super.getStaticObjectField(vm, cls, signature));
    }

    @Override
    public int getStaticIntField(BaseVM vm, DvmClass cls, String signature) {
        if ("android/os/Build$VERSION->SDK_INT:I".equals(signature)) return 34;
        if ("android/media/AudioManager->STREAM_SYSTEM:I".equals(signature)) return 1;
        return orMissing(signature, 0, () -> super.getStaticIntField(vm, cls, signature));
    }

    /** Answers JNI calls unidbg does not know with a default instead of killing the SDK thread. */
    private static <T> T orMissing(String signature, T fallback, java.util.function.Supplier<T> call) {
        try {
            return call.get();
        } catch (UnsupportedOperationException e) {
            if (TRACE || TRACE_JNI) System.out.println("[jni] no answer for " + signature);
            return fallback;
        }
    }

    private static String brief(DvmObject<?> o) {
        if (o == null) return "null";
        Object v = o.getValue();
        String s = String.valueOf(v);
        return s.length() > 80 ? s.substring(0, 80) + "..." : s;
    }
}
