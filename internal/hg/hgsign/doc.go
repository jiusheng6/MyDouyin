// Package hgsign signs Hongguo (com.phoenix.read) app API requests with
// x-medusa v5, x-helios and (for most entry points) x-gorgon headers.
//
// Exact headers emitted by each entry point:
//   - SignGET / SignPOST (and SignGETE / SignPOSTE): x-khronos, x-gorgon,
//     x-helios, x-medusa v5, plus 4-byte timestamp stub headers x-argus
//     (base64 of little-endian khronos) and x-ladon (base64 of big-endian
//     khronos). POST adds Content-Type and x-ss-stub (uppercase MD5 hex of the
//     wire body bytes). They do NOT emit a 551 x-argus or full x-ladon.
//   - SignPlaybackV5: x-khronos, x-helios and x-medusa v5 only (plus
//     Content-Type/x-ss-stub when body != nil); it emits neither x-gorgon nor
//     x-argus/x-ladon.
//   - SignPlaybackLegacy: starts from the SignPOST-style header set
//     (x-gorgon, x-helios, x-medusa v5, x-khronos and body stub), then replaces
//     x-argus with the real Argus 551 (Simon + AES) envelope and x-ladon with
//     the 34-round ARX Ladon signature bound to x-khronos. x-medusa stays on
//     the request.
//
// All entry points append (or fill) ts/_rticket or _rticket to find a supported
// x-medusa field-13 variant and never seal a zero medusaV5Input on miss.
//
// Core primitives are copied from github.com/margbug01/openhongguo
// internal/protocol/sign at v0.4.2-0.20261202073047-cb2a78aaa519 (aes, const,
// f13, f13_v5, gorgon, helios, medusa, medusa_device, medusa_v5, playback,
// playback_v5, prim, proto, request, sm3, and the playback v5 constants and
// AES), because that package is internal to the module and account/playback
// requests need it directly. SignProfile configures per-call signing fields
// without global mutable state.
package hgsign
