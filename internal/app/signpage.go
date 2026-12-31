package app

// readSignPage is a lightweight same-origin HTML host loaded at douyinHome for
// read-only pageGet fallbacks (such as search when direct Go HTTP is held back).
// Unlike full douyinHome (~500 MB React + xgplayer + WebAssembly), it loads only
// Douyin's standalone bdms / webmssdk / sdk-glue signing scripts (~60-80 MB,
// ~0% idle CPU) without obsolete ucSecureConsumerSDK. Writes, login, and visible
// verification still load full douyinHome so live securitySDK + DTraitSDK run.
const readSignPage = `<!DOCTYPE html><html><head><meta charset="utf-8">
<script>window.__mdSignPage = true;</script>
<script src="https://lf-security.bytegoofy.com/obj/security-secsdk/runtime_bundler_34.js" project-id="34" crossorigin="anonymous"></script>
<script src="https://lf-c-flwb.bytetos.com/obj/rc-client-security/c-webmssdk/1.0.0.20/webmssdk.es5.js" crossorigin="anonymous"></script>
<script src="https://lf-c-flwb.bytetos.com/obj/rc-client-security/web/glue/1.0.0.64-fix.01/sdk-glue.js" data-sdk-glue-default="load" crossorigin="anonymous"></script>
<script>
(function() {
  if (!window._SdkGlueInit) return;
  window._SdkGlueInit({
    self: { aid: 6383, pageId: 6241 },
    bdms: {
      aid: 6383,
      pageId: 6241,
      paths: ["^/webcast/", "^/aweme/v1/", "^/aweme/v2/", "/douplus/", "^/api/ad/v1/inspire", "/v1/message/send", "^/live/", "^/captcha/", "^/ecom/", "^/luna/pc"],
      boe: false,
      ddrt: 8.5,
      ic: 8.5
    },
    verifyCenter: {
      interceptPathList: {
        include: ["^/webcast/", "^/aweme/v1/", "^/aweme/v2/", "/douplus/", "/v1/message/send", "^/live/", "^/captcha/", "^/ecom/", "^/api/ad/v1/inspire"],
        exclude: ["^/aweme/v1/play/", "douyinvod\\.com"]
      },
      commonOptions: { aid: 6383, pageId: 6241 },
      nocaptchaOptions: { enabled: true },
      captchaOptions: { ele: "captcha_container", showMode: "mask" }
    }
  }, {
    verifyCenter: { srcList: ["https://lf-rc1.yhgfb-cn-static.com/obj/rc-verifycenter/sec_sdk_build/4.0.28/captcha/index.js", "https://lf-rc2.yhgfb-cn-static.com/obj/rc-verifycenter/sec_sdk_build/4.0.28/captcha/index.js"] },
    bdms: { srcList: ["https://p-pc-weboff.byteimg.com/tos-cn-i-9r5gewecjs/bdms_1.0.1.19_fix.js", "https://lf-c-flwb.bytetos.com/obj/rc-client-security/web/stable/1.0.1.19-fix.01/bdms.js", "https://lf-headquarters-speed.yhgfb-cn-static.com/obj/rc-client-security/web/stable/1.0.1.19-fix.01/bdms.js"] }
  });
})();
</script>
</head><body><div id="captcha_container"></div></body></html>`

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
