package app

// liveFrontierSignPage is a one-shot HTML host loaded at
// https://live.douyin.com/robots.txt to compute webmssdk frontierSign
// ({ "X-MS-STUB": stub }) -> X-Bogus for pure-Go Douyin live WebSocket push,
// allowing the ephemeral WebView to be destroyed immediately after signing.
const liveFrontierSignPage = `<!DOCTYPE html><html><head><meta charset="utf-8">
<script src="https://lf-c-flwb.bytetos.com/obj/rc-client-security/c-webmssdk/1.0.0.53/webmssdk.es5.js" crossorigin="anonymous"></script>
<script>
if (!window.byted_acrawler && !window.BDMS) {
  var s = document.createElement("script");
  s.src = "https://lf-c-flwb.bytetos.com/obj/rc-client-security/c-webmssdk/1.0.0.20/webmssdk.es5.js";
  s.crossOrigin = "anonymous";
  document.head.appendChild(s);
}
</script>
</head><body></body></html>`
