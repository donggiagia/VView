// Drives VView's own viewer page through WebView2's debugging port.
const fs=require('fs');
(async()=>{
 const l=await (await fetch('http://127.0.0.1:19333/json')).json();
 const p=l.find(x=>x.type==='page'); const ws=new WebSocket(p.webSocketDebuggerUrl);
 await new Promise(r=>ws.onopen=r); let id=0; const wait={};
 ws.onmessage=m=>{const d=JSON.parse(m.data); if(wait[d.id])wait[d.id](d.result||d.error)};
 const cmd=(method,params={})=>new Promise(r=>{wait[++id]=r;ws.send(JSON.stringify({id,method,params}))});
 const js=async e=>{const r=await cmd('Runtime.evaluate',{expression:e,returnByValue:true});return r.result.value};
 const sleep=t=>new Promise(r=>setTimeout(r,t));
 for(let i=0;i<40&&!(await js("document.getElementById('veil').hidden"));i++)await sleep(200);
 const r=JSON.parse(await js("JSON.stringify(document.getElementById('screen').getBoundingClientRect())"));
 console.log('canvas',Math.round(r.width)+'x'+Math.round(r.height));
 const x=r.x+r.width/2,y=r.y+r.height/4;
 for(const b of ['left','right']){await cmd('Input.dispatchMouseEvent',{type:'mousePressed',x,y,button:b,clickCount:1});await cmd('Input.dispatchMouseEvent',{type:'mouseReleased',x,y,button:b,clickCount:1});}
 await cmd('Input.dispatchMouseEvent',{type:'mouseWheel',x,y,deltaX:0,deltaY:100});
 const k=(type,code,key,vk)=>cmd('Input.dispatchKeyEvent',{type,code,key,windowsVirtualKeyCode:vk});
 await k('rawKeyDown','ControlLeft','Control',17);await k('rawKeyDown','KeyC','c',67);await k('keyUp','KeyC','c',67);await k('keyUp','ControlLeft','Control',17);
 await k('rawKeyDown','F5','F5',116);await k('keyUp','F5','F5',116);
 await k('rawKeyDown','ShiftLeft','Shift',16);
 await js("window.dispatchEvent(new Event('blur'))"); await sleep(300);
 await js("(()=>{const c=document.getElementById('combo');c.value='AltLeft Tab';c.dispatchEvent(new Event('change'))})()"); await sleep(200);
 await js("(()=>{const c=document.getElementById('mon');c.value='1';c.dispatchEvent(new Event('change'))})()"); await sleep(1200);
 console.log('after switching monitor:',await js("document.getElementById('screen').width+'x'+document.getElementById('screen').height"));
 process.exit(0)})().catch(e=>{console.log('ERR',e);process.exit(1)});
