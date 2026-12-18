import { chromium } from "playwright";
// Usage: node take-shots.mjs <repo root>   (vite on :1420; playwright resolvable from this script's directory or NODE_PATH)
const ROOT=process.argv[2]??process.cwd();
const OUT=`${ROOT}/docs/design/ask-phase0/shots`;
const MOCK=`${ROOT}/desktop/test/tauri-mock.js`;
const sizes={desktop:{width:1280,height:800},phone:{width:390,height:844}};
const b = await chromium.launch(); const report={};
const measure = (p) => p.evaluate(() => {
  const se=document.scrollingElement; const out={};
  out.doc={scrollWidth:se.scrollWidth,clientWidth:se.clientWidth};
  const dlg=[...document.querySelectorAll('[role=dialog]')].find(d=>d.textContent.includes('Ask Claude about'));
  const vw=innerWidth, vh=innerHeight;
  out.dialog=null;
  if(dlg){const r=dlg.getBoundingClientRect(); out.dialog={x:r.x,y:r.y,w:r.width,h:r.height,scrollWidth:dlg.scrollWidth,clientWidth:dlg.clientWidth};
    const els=[...dlg.querySelectorAll("button,textarea,summary,input")].filter(e=>e.offsetParent!==null||getComputedStyle(e).position==="fixed");
    out.controls=els.map(e=>{const r=e.getBoundingClientRect();const cs=getComputedStyle(e);return {tag:e.tagName,text:(e.innerText||e.getAttribute("aria-label")||e.labels?.[0]?.innerText||"").trim().slice(0,24),x:Math.round(r.x),y:Math.round(r.y),w:Math.round(r.width),h:Math.round(r.height),right:Math.round(r.right),bottom:Math.round(r.bottom),
      clipped:r.right>vw+0.5||r.left<-0.5||r.bottom>vh+0.5&&false, minH:cs.minHeight};});
    // overlaps
    const ov=[];for(let i=0;i<els.length;i++)for(let j=i+1;j<els.length;j++){if(els[i].contains(els[j])||els[j].contains(els[i]))continue;const a=els[i].getBoundingClientRect(),c=els[j].getBoundingClientRect();
      if(a.width&&c.width&&a.left<c.right-0.5&&c.left<a.right-0.5&&a.top<c.bottom-0.5&&c.top<a.bottom-0.5)ov.push([els[i].innerText?.slice(0,15),els[j].innerText?.slice(0,15)]);}
    out.overlaps=ov;
    // any descendant wider than dialog
    out.overflowing=[...dlg.querySelectorAll("*")].filter(e=>{const r=e.getBoundingClientRect();return r.width&&(r.right>dlg.getBoundingClientRect().right+0.5)}).map(e=>e.tagName+"."+String(e.className).slice(0,30)).slice(0,5);
  }
  return out;});
for (const [name,vp] of Object.entries(sizes)) {
  const p = await b.newPage({viewport:vp});
  await p.addInitScript({path:MOCK});
  await p.goto("http://localhost:1420/"); await p.waitForTimeout(1000);
  await p.getByRole("button",{name:/^Reviews/}).first().click(); await p.waitForTimeout(600);
  await p.evaluate(()=>{window.__askCalls=[];const m=window.__TAURI_MOCK__;const orig=m.handlers.reviews_ask;window.__orig=orig;
    window.__release=null;m.handlers.ask_timings_record=({marks})=>{const t0=marks.t0??Date.now();return {v:1,workspace:'w',ws:{ws_started:t0+40,workspace_ready:t0+900,session_started:t0+1380},desktop:{...marks,first_token:t0+3200}};};window.__fail=false;
    m.handlers.reviews_ask=(a)=>{window.__askCalls.push(performance.now());return new Promise((res,rej)=>{window.__release=()=>res(orig(a));window.__rej=()=>rej({code:"ws_timeout",message:"ws did not answer within 30 s while creating the workspace"});});};});
  const askBtn=()=>({click:async()=>{ if(await p.getByRole("button",{name:/Ask Claude/}).count()){await p.getByRole("button",{name:/Ask Claude/}).first().click();return;}
    const mores=p.getByRole("button",{name:"More actions"}); for(let i=await mores.count()-1;i>=0;i--){await mores.nth(i).click();await p.waitForTimeout(300); const it=p.getByRole("menuitem",{name:/Ask Claude/}); if(await it.count()){await it.first().click();return;} await p.keyboard.press("Escape");} throw new Error("no ask item");}});
  await p.getByText("Add rate limiting to login").first().click(); await p.waitForTimeout(900);
  const r={};
  // starting
  const tClick=Date.now();
  await askBtn().click();
  const dlg=p.locator('[role=dialog]',{hasText:'Ask Claude about'}); await dlg.waitFor({state:"visible",timeout:3000});
  r.dialogVisibleMs=Date.now()-tClick;
  r.reviewsAskResolvedBeforeDialog=false; // handler still pending
  r.pendingAtOpen=await p.evaluate(()=>window.__release!==null);
  const ta=dlg.getByLabel("Your question"); await ta.fill("Why does the limiter key on IP and not account? Please check the tests too.");
  await p.waitForTimeout(1300);
  r.starting=await measure(p); await p.screenshot({path:`${OUT}/ask-starting-${name}.png`});
  // ready
  await p.evaluate(()=>window.__release()); await dlg.getByText("Ready for your question").waitFor({timeout:3000});
  await dlg.getByText("Timings").click(); await p.waitForTimeout(500);
  await p.getByRole('status').getByRole('button').first().click({timeout:1500}).catch(()=>{}); await p.waitForTimeout(600);
  r.toast=await p.evaluate(()=>{const t=document.querySelector('[role=status],[role=alert],[class*=oast]');if(!t)return null;const r=t.getBoundingClientRect();const d=[...document.querySelectorAll('[role=dialog]')].find(x=>x.textContent.includes('Ask Claude about'));const rows=[...d.querySelectorAll('code, button, summary')].filter(e=>{const q=e.getBoundingClientRect();return q.width&&q.top<r.bottom&&q.bottom>r.top&&q.left<r.right&&q.right>r.left}).map(e=>e.textContent.trim().slice(0,20));return {x:r.x,y:r.y,w:r.width,h:r.height,coversInDialog:rows};});
  r.ready=await measure(p); await p.screenshot({path:`${OUT}/ask-ready-${name}.png`});
  // error: new page state
  await p.reload(); await p.waitForTimeout(1000);
  await p.getByRole("button",{name:/^Reviews/}).first().click(); await p.waitForTimeout(600);
  await p.evaluate(()=>{const m=window.__TAURI_MOCK__;m.handlers.reviews_ask=()=>Promise.reject({code:"ws_timeout",message:"ws did not answer within 30 s while creating the workspace"});});
  await p.getByText("Add rate limiting to login").first().click(); await p.waitForTimeout(500);
  await askBtn().click(); await dlg.getByRole("button",{name:"Try again"}).waitFor({timeout:4000}); await p.waitForTimeout(500);
  r.error=await measure(p); await p.screenshot({path:`${OUT}/ask-error-${name}.png`});
  report[name]=r; await p.close();
}
console.log(JSON.stringify(report,null,1)); await b.close();
