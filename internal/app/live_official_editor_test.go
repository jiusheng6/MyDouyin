package app

import (
	"os/exec"
	"strings"
	"testing"
)

func TestLiveCommentEditorUsesOnlyUserInput(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node for isolated page")
	}
	script := liveEditorScript("456", "123")
	for _, bad := range []string{"dispatchEvent", "insertText", "execCommand", ".send(", "fetch("} {
		if strings.Contains(script, bad) {
			t.Fatalf("editor must not submit on behalf of the user: %s", bad)
		}
	}
	const fixture = `
const assert=require('node:assert/strict')
const location={origin:'https://live.douyin.com',pathname:'/456',href:'https://live.douyin.com/456'}
let visible=false,style
const document={
  createElement:()=>({}),
  querySelector:()=>({}),
  documentElement:{
    appendChild:e=>style=e.textContent,
    setAttribute:()=>visible=true, removeAttribute:()=>visible=false,
    hasAttribute:()=>visible
  }
}
const window={WebSocket:class extends EventTarget{constructor(url){super();this.url=url}},addEventListener(){}}
window.top=window
class XMLHttpRequest extends EventTarget {open(method,url){return 'original'}}
`
	const check = `
assert.ok(style.includes('#chatInput'))
const open=id=>{
 const s=new window.WebSocket('wss://example.douyin.com/webcast/im/push/v2/?room_id='+id)
 s.dispatchEvent(new Event('open'));return s
}
const wrong=open('789')
assert.equal(visible,false)
const current=open('123')
wrong.dispatchEvent(new Event('close'))
assert.equal(visible,true)
assert.equal(window.myDouyinEditorResult(),'ready')
const xhr=new XMLHttpRequest()
assert.equal(xhr.open('GET','/webcast/room/chat/?room_id=123'),'original')
xhr.status=200
xhr.responseText=JSON.stringify({status_code:0,data:{msg_id_str:'100'}})
xhr.dispatchEvent(new Event('loadend'))
assert.equal(window.myDouyinEditorResult(),'accepted')
assert.equal(window.myDouyinEditorResult(),'')
current.dispatchEvent(new Event('close'))
assert.equal(visible,false)
`
	cmd := exec.CommandContext(t.Context(), node, "-")
	cmd.Stdin = strings.NewReader(fixture + script + check)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("official input: %s: %v", out, err)
	}
}
