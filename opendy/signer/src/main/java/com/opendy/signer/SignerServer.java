package com.opendy.signer;

import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpServer;

import java.io.ByteArrayInputStream;
import java.io.File;
import java.io.IOException;
import java.io.InputStream;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.security.MessageDigest;
import java.util.HexFormat;
import java.util.Map;
import java.util.regex.Matcher;
import java.util.regex.Pattern;
import java.util.stream.Collectors;

/**
 * GET /ready and POST /feature-hash {"url","body_hex"} -> {"headers":{...}}.
 *
 * Environment variables (every default preserves Douyin 41.7.0 behaviour):
 *   SIGNER_SO_PATH               path to libmetasec_ml.so (default lib/arm64-v8a/libmetasec_ml.so)
 *   SIGNER_HOST                  bind address (default 127.0.0.1)
 *   SIGNER_PORT                  bind port (default 19831)
 *   SIGNER_TOKEN                 bearer token; required when SIGNER_HOST is not loopback
 *   SIGNER_PACKAGE               app packageName (default com.ss.android.ugc.aweme)
 *   SIGNER_VERSION_NAME          app versionName (default 41.7.0)
 *   SIGNER_UPDATE_VERSION_CODE   app updateVersionCode (default 41070100)
 *   SIGNER_NATIVE_CONFIG_JSON    inline native init config JSON (highest priority)
 *   SIGNER_NATIVE_CONFIG_PATH    file path of native init config JSON (next priority)
 *   (default when neither is set: classpath /native-config.json)
 *   SIGNER_TRACE / SIGNER_TRACE_JNI  enable verbose native callback/JNI logging
 *
 * Hongguo (com.phoenix.read) native signer setup is documented in
 * docs/hongguo-native-signer.md and opendy/signer/README.md.
 */
public final class SignerServer {
    private static final int MAX_REQUEST = 4 << 20;

    public static void main(String[] args) throws Exception {
        System.setIn(new ByteArrayInputStream(new byte[0])); // unidbg's debugger must not wait for input
        File library = new File(env("SIGNER_SO_PATH", "lib/arm64-v8a/libmetasec_ml.so"));
        String host = env("SIGNER_HOST", "127.0.0.1");
        int port = Integer.parseInt(env("SIGNER_PORT", "19831"));
        String token = env("SIGNER_TOKEN", "");
        if (!library.isFile()) {
            System.err.println("opendy-signer: " + library + " not found; see README.md for how to extract it from the APK");
            System.exit(1);
        }
        InetAddress address = InetAddress.getByName(host);
        if (token.isEmpty() && !address.isLoopbackAddress()) {
            System.err.println("opendy-signer: SIGNER_TOKEN is required when SIGNER_HOST is not a loopback address");
            System.exit(1);
        }
        String config;
        try {
            config = loadNativeConfig();
        } catch (Exception e) {
            System.err.println("opendy-signer: failed to load native config: " + e.getMessage());
            System.exit(1);
            return;
        }
        Metasec metasec = new Metasec(library, config);

        HttpServer server = HttpServer.create(new InetSocketAddress(address, port), 0);
        server.createContext("/ready", x -> send(x, 200, "{\"ready\":true}"));
        // The default executor runs handlers one at a time, which Metasec needs.
        server.createContext("/feature-hash", x -> {
            if (!token.isEmpty() && !authorized(x, token)) {
                send(x, 401, "{\"error\":\"unauthorized\"}");
                return;
            }
            String request = new String(x.getRequestBody().readNBytes(MAX_REQUEST), StandardCharsets.UTF_8);
            String url = jsonString(request, "url");
            if (!url.startsWith("http")) {
                send(x, 400, "{\"error\":\"url is required\"}");
                return;
            }
            try {
                Map<String, String> headers = metasec.sign(url, HexFormat.of().parseHex(jsonString(request, "body_hex")));
                if (!headers.containsKey("X-Medusa") && !headers.containsKey("x-medusa")) {
                    send(x, 502, "{\"error\":\"the SDK did not sign; it returned " + headers.keySet() + "\"}");
                    return;
                }
                send(x, 200, headers.entrySet().stream()
                        .map(e -> "\"" + e.getKey() + "\":\"" + e.getValue().replace("\\", "\\\\").replace("\"", "\\\"") + "\"")
                        .collect(Collectors.joining(",", "{\"headers\":{", "}}")));
            } catch (RuntimeException e) {
                e.printStackTrace();
                send(x, 500, "{\"error\":\"signing failed\"}");
            }
        });
        server.start();
        System.out.println("opendy-signer listening on " + server.getAddress()
                + " package=" + env("SIGNER_PACKAGE", Metasec.DEFAULT_PACKAGE)
                + " version=" + env("SIGNER_VERSION_NAME", Metasec.DEFAULT_VERSION_NAME));
    }

    /** Config priority: SIGNER_NATIVE_CONFIG_JSON > SIGNER_NATIVE_CONFIG_PATH > classpath /native-config.json. */
    static String loadNativeConfig() throws IOException {
        String inline = env("SIGNER_NATIVE_CONFIG_JSON", "");
        if (!inline.isEmpty()) return inline.trim();
        String path = env("SIGNER_NATIVE_CONFIG_PATH", "");
        if (!path.isEmpty()) return Files.readString(Path.of(path), StandardCharsets.UTF_8).trim();
        try (InputStream in = SignerServer.class.getResourceAsStream("/native-config.json")) {
            if (in == null) throw new IOException("classpath /native-config.json not found (set SIGNER_NATIVE_CONFIG_PATH or SIGNER_NATIVE_CONFIG_JSON)");
            return new String(in.readAllBytes(), StandardCharsets.UTF_8).trim();
        }
    }

    private static String env(String key, String fallback) {
        return Metasec.env(key, fallback);
    }

    private static boolean authorized(HttpExchange x, String token) {
        String given = String.valueOf(x.getRequestHeaders().getFirst("Authorization"));
        return MessageDigest.isEqual(given.getBytes(StandardCharsets.UTF_8), ("Bearer " + token).getBytes(StandardCharsets.UTF_8));
    }

    /** Reads a string member. URLs and hex need no escapes beyond the \\u0026 Go writes for '&'. */
    private static String jsonString(String json, String key) {
        Matcher m = Pattern.compile("\"" + key + "\"\\s*:\\s*\"([^\"]*)\"").matcher(json);
        return m.find() ? m.group(1).replace("\\u0026", "&").replace("\\/", "/") : "";
    }

    private static void send(HttpExchange x, int status, String json) throws IOException {
        byte[] body = json.getBytes(StandardCharsets.UTF_8);
        x.getResponseHeaders().set("Content-Type", "application/json");
        x.sendResponseHeaders(status, body.length);
        x.getResponseBody().write(body);
        x.close();
    }
}
