'use strict';
const $=id=>document.getElementById(id);
const sheet=$('sheet'),body=$('body');
let session={},offset=0,revision=0,purchasePending=false,toastTimer;
const products=new Map();
function node(tag,text,cls){
 const el=document.createElement(tag);
 if(text!=null)el.textContent=text;
 if(cls)el.className=cls;
 return el;
}
function button(name,fn,cls='primary'){
 const b=node('button',name,cls);b.type='button';b.onclick=()=>run(b,fn);return b;
}
function notice(t){
 if(sheet.open){$('error').textContent=t;return;}
 $('toast').textContent=t;$('toast').hidden=false;
 clearTimeout(toastTimer);toastTimer=setTimeout(()=>$('toast').hidden=true,4000);
}
async function run(b,fn){
 if(b.disabled)return;
 b.disabled=true;$('error').textContent='';
 try{await fn();}catch(e){notice(e.message);}finally{b.disabled=false;}
}
async function api(path,data){
 const opts={cache:'no-store',signal:AbortSignal.timeout(15000),redirect:'error'};
 if(data!==undefined)Object.assign(opts,{method:'POST',headers:{'Content-Type':'application/json','X-Store-Action':'1'},body:JSON.stringify(data)});
 let r;
 try{r=await fetch('/api/'+path,opts);}catch{throw Error('网络异常，请稍后刷新订单确认结果');}
 if(r.status===204)return;
 const res=await r.json();
 if(r.status===401&&session.loggedIn){session.loggedIn=false;account();}
 if(!r.ok)throw Error(r.status>=500?'服务繁忙，请稍后重试':res.message||'请求失败');
 return res.data??res;
}
function modal(title,tag){
 revision++;body.replaceChildren();
 $('title').textContent=title;$('tag').textContent=tag;$('error').textContent='';
 if(!sheet.open)sheet.showModal();
 return revision;
}
function money(n){return '¥'+(Number(n)/100).toFixed(2);}
function ticker(to){
 const t=node('time');t.dataset.end=to;tick(t);return t;
}
function tick(t){
 const seconds=Math.max(0,Math.ceil((Number(t.dataset.end)-Date.now()-offset)/1000));
 t.textContent=Number.isFinite(seconds)?[Math.floor(seconds/3600),Math.floor(seconds/60)%60,seconds%60].map(n=>String(n).padStart(2,'0')).join(':'):'—';
 const action=t.closest('article')?.querySelector('.buy');
 if(seconds===0&&action){action.textContent='本场已结束';action.disabled=true;}
}
setInterval(()=>document.querySelectorAll('time[data-end]').forEach(tick),1000);
function account(){
 $('account').textContent=session.loggedIn?'退出':'登录';
 $('mode').textContent=session.driver==='wallet'?'测试钱包 · 不扣真钱':'支付宝沙箱 · 仅供测试';
}
async function identify(){
 session=await api('session');offset=session.serverTime-Date.now();account();
}
function login(next){
 const rev=modal('邮箱验证码登录','拾刻  /  账户');
 body.append($('login').content.cloneNode(true));
 const form=$('verify'),send=$('send');
 send.onclick=async()=>{
  if(!form.email.reportValidity()||send.disabled)return;
  send.disabled=true;$('error').textContent='';
  try{
   const info=await api('session/send',{email:form.email.value});
   if(rev!==revision)return;
   $('hint').textContent='验证码已发送，请查看收件箱。5 分钟内有效。';
   form.code.focus();
   let n=info.cooldown;
   send.textContent=n+'s';
   const timer=setInterval(()=>{
    if(--n<=0||rev!==revision){clearInterval(timer);send.disabled=false;send.textContent='重新发送';}
    else send.textContent=n+'s';
   },1000);
  }catch(e){send.disabled=false;notice(e.message);}
 };
 form.onsubmit=e=>{
  e.preventDefault();
  run(form.querySelector('.primary'),async()=>{
   await api('session/verify',{email:form.email.value,code:form.code.value});
   session.loggedIn=true;account();
   if(revision!==rev)return;
   if(next)await next();else{sheet.close();notice('登录成功');}
  });
 };
}
function card(a,p){
 const art=node('article',null,'card'),info=node('div',null,'info');
 const image=$('poster').content.cloneNode(true);
 if(!p.productName.includes('高并发')){const text=image.querySelectorAll('text');text[1].textContent='01';text[2].textContent='LIMITED DROP';}
 if(p.productImage?.startsWith('https://')&&!p.productImage.includes('example.com/')){
  const img=new Image();img.alt=p.productName;img.referrerPolicy='no-referrer';
  const slot=image.querySelector('.art');img.onload=()=>slot.replaceChildren(img);img.src=p.productImage;
 }
 const active=a.activityOpen&&Date.parse(a.endTime)>Date.now()+offset;
 const clock=node('div',null,'clock');
 clock.append(node('b',active?'抢购中':'未开放'));
 if(active)clock.append('距结束',ticker(Date.parse(a.endTime)));
 const price=node('div',null,'price');
 price.append(node('strong',money(p.seckillPrice)));
 if(p.originalPrice>p.seckillPrice)price.append(node('del',money(p.originalPrice)),node('em','省 '+money(p.originalPrice-p.seckillPrice)));
 const spec=node('div',null,'spec');
 spec.append(node('span','活动总量 '+p.activityStock+' 件'),node('span',a.purchaseLimit?'每人限购 '+a.purchaseLimit+' 件':'每次购买 1 件'));
 const buy=button(active?'立即抢购':'暂不可购买',()=>session.loggedIn?submit(a,p):login(()=>submit(a,p)),'primary buy');
 buy.disabled=!active;
 info.append(clock,node('h1',p.productName||p.skuNo),node('p',a.activityName),price,spec,buy);
 art.append(image,info);products.set(a.activityNo+'/'+p.skuNo,p.productName);return art;
}
async function catalog(){
 const list=await api('activities');
 const events=Array.isArray(list)?list:[];
 events.sort((a,b)=>(b.activityStatus===1)-(a.activityStatus===1));
 $('events').replaceChildren();
 if(!events.length){$('catalog').replaceChildren(node('p','暂无活动，请稍后刷新。'));return;}
 let selected;
 async function display(a){
  selected=a;
  const d=await api('activities/'+encodeURIComponent(a.activityNo));
  if(selected!==a)return;
  for(const [i,b] of Array.from($('events').children).entries())b.classList.toggle('active',events[i]===a);
  const items=(d.products||[]).map(p=>card(d,p));
  $('catalog').replaceChildren(...(items.length?items:[node('p','本场商品尚未上架')]));
 }
 if(events.length>1)for(const a of events)$('events').append(button(a.activityName,()=>display(a),''));
 await display(events[0]);
}
const delay=n=>new Promise(resolve=>setTimeout(resolve,n));
async function submit(a,p){
 if(purchasePending)return;
 purchasePending=true;
 const rev=modal('正在排队','拾刻  /  抢购');
 body.append(node('p','正在为你确认库存，请勿重复提交。','wait'));
 try{
  const result=await api('seckill/part-in',{activityNo:a.activityNo,skuNo:p.skuNo,quantity:1});
  if(!result.queued||!result.token)throw Error(result.message||'暂时无法排队');
  for(let i=0;i<24&&revision===rev;i++){
   await delay(i<4?400:1000);
   const state=await api('seckill/queue/check',{traceId:result.token});
   if(revision!==rev)return;
   if(state.pollStatus==='2'&&state.orderNo){await checkout(state.orderNo);return;}
   if(state.pollStatus==='0')throw Error('本次未抢到，请刷新活动查看库存。');
  }
  if(revision===rev)throw Error('订单仍在处理中，请稍后查看我的订单。');
 }catch(e){
  if(revision===rev){modal('查看抢购结果','拾刻  /  抢购');body.append(node('p',e.message),button('我的订单',orders));}
 }finally{purchasePending=false;}
}
function item(o){
 const group=node('div',null,'line');
 const head=node('div',null,'bar');
 const states={PENDING_PAY:'待支付',CLOSED:'已关闭',PAID:'已支付'};
 head.append(node('b',products.get(o.activityNo+'/'+o.skuNo)||'商品 '+o.skuNo),node('small',states[o.status]||o.status,o.status==='PAID'?'ok':''));
 group.append(head,node('p',money(o.payAmount)+'　× '+o.quantity+' 件'),node('code',o.orderNo));
 return group;
}
async function orders(){
 if(!session.loggedIn){login(orders);return;}
 const rev=modal('我的订单','拾刻  /  订单');
 const list=await api('user/orders');
 if(rev!==revision)return;
 if(!Array.isArray(list)||list.length===0)body.append(node('p','暂无订单，去看看今天的活动吧。'));
 else for(const o of list){
  const row=item(o);
  if(o.status==='PENDING_PAY')row.append(button('去支付',()=>checkout(o.orderNo)));
  body.append(row);
 }
 body.append(button('刷新订单',orders,'dark'));
}
async function checkout(no){
 const rev=modal('确认支付','拾刻  /  收银台');
 const o=await api('orders/'+encodeURIComponent(no));
 if(rev!==revision)return;
 body.append(item(o));
 if(o.status!=='PENDING_PAY'){body.append(button('查看订单',orders));return;}
 const p=await api('pay/prepay',{orderNo:no});
 if(rev!==revision)return;
 const line=node('div',null,'bar');
 line.append('剩余支付时间',ticker(p.expiresAtUnix*1000));body.append(line);
 if(p.payChannel==='wallet'){
  body.append(node('p','测试钱包余额 '+money(p.balanceFen)+'，仅使用虚拟余额。'));
  const confirm=button('确认支付 '+money(o.payAmount),async()=>{
   await api('pay/confirm',{orderNo:no,prepayId:p.prepayId});
   if(rev!==revision)return;
   const after=await api('orders/'+encodeURIComponent(no));
   if(rev!==revision)return;
   modal(after.status==='PAID'?'支付成功':'正在确认支付','拾刻  /  测试钱包');
   body.append(item(after),button('查看订单',orders));
  });
  if(p.balanceFen<o.payAmount){confirm.disabled=true;confirm.textContent='测试余额不足';}
  body.append(confirm);
 }else if(p.payChannel==='alipay_sandbox'){
  const link=new URL(p.checkoutUrl);
  if(link.origin!=='https://openapi-sandbox.dl.alipaydev.com')throw Error('支付地址异常');
  body.append(node('p','将跳转到支付宝沙箱。返回后请刷新订单，支付结果以后台确认为准。'),button('前往支付宝沙箱',()=>location.assign(link.href)));
 }else throw Error('支付方式未启用');
}
$('orders').onclick=()=>run($('orders'),orders);
$('account').onclick=()=>run($('account'),async()=>{
 if(!session.loggedIn){login();return;}
 await api('session/logout',{});session.loggedIn=false;account();body.replaceChildren();notice('已退出登录');
});
$('close').onclick=()=>sheet.close();
sheet.onclose=()=>{revision++;body.replaceChildren();};
$('reload').onclick=()=>run($('reload'),catalog);
$('home').onclick=()=>location.assign('/');
(async()=>{
 try{
  await identify();await catalog();
  if(new URLSearchParams(location.search).has('orders')){history.replaceState(null,'','/');await orders();}
 }catch(e){if(sheet.open)notice(e.message);else $('catalog').replaceChildren(node('p','加载失败，请刷新页面重试。'));}
})();
