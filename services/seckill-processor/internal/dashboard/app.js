'use strict';
const $ = id => document.getElementById(id);
const labels = {all:'全部状态',pending:'等待中',running:'执行中',retrying:'重试中',failed:'已失败',succeeded:'已完成',skipped:'已跳过'};
const tabs = ['任务记录','定时任务','队列','Worker','操作记录'];
let token='', tab=0, offset=0, order='', view, saving=false, generation=0;
function el(type,text,css){
  const n=document.createElement(type);
  if(text!==undefined)n.textContent=text;
  if(css)n.className=css;
  return n;
}
function message(text){$('message').textContent=text; $('message').hidden=!text;}
function time(value){
  if(!value || value.startsWith('0001'))return '—';
  return new Date(value).toLocaleString('zh-CN',{month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',second:'2-digit',hour12:false});
}
function span(ms){
  if(ms>=60000)return +(ms/60000).toFixed(1)+' min';
  if(ms>=1000)return +(ms/1000).toFixed(1)+' s';
  return ms+' ms';
}
function badge(r){return el('span',labels[r.state]||'未知','tag '+r.state);}
function trace(id){
  if(!/^[a-f0-9]{32}$/i.test(id))return '—';
  const a=el('a',id.slice(0,10)+' ↗');
  a.title=id;a.href=view.jaeger+'/trace/'+id;a.target='_blank';a.rel='noopener noreferrer';
  return a;
}
function detail(title,subtitle){
  const box=el('div',title);
  if(subtitle)box.append(el('em',subtitle));
  return box;
}
function row(...cells){
  const tr=el('tr');
  for(const value of cells){const td=el('td');td.append(value??'—');tr.append(td);}
  $('rows').append(tr);
}
function retry(r){
  if(!r.canRetry || r.queue!==view.queue || r.name!=='close_order' ||
    !(r.state==='failed'||(r.state==='pending' && Date.parse(r.next)<Date.parse(view.now))))return '—';
  const b=el('button','重试');
  b.disabled=view.paused || saving;
  b.onclick=()=>control('retry/'+r.id,'重新投递订单 '+r.ref+' 的关单任务？',b);
  return b;
}
function render(){
  if(!view)return;
  const {snapshot:s,metrics:m,paused,queue,depths}=view;
  $('queue').textContent=queue;
  $('live').textContent='已更新 · '+time(view.now);
  $('toggle').textContent=paused?'恢复关单':'暂停关单';
  $('toggle').className=paused?'primary':'';
  $('alerts').textContent=view.alerts.join('　·　');
  const counts=s.counts;
  const cards=[['待执行',counts.pending],['执行 / 重试',counts.running+' / '+counts.retrying],['失败',counts.failed],
    ['近 1 分钟完成数',m.minute],['成功率',m.sample?(100*m.succeeded/m.sample).toFixed(1)+'%':'—'],['执行耗时 P99',m.sample?span(m.p99):'—']];
  $('metrics').replaceChildren(...cards.map(([name,val])=>{const a=el('article',name);a.append(el('strong',val));return a;}));
  $('note').textContent='后 3 项统计最近 500 条终态中的 '+m.sample+' 条成功与失败结果，含定时任务。';
  for(const option of $('state').options){
    option.textContent=labels[option.value]+(option.value==='all'?'':' · '+counts[option.value]);
  }
  Array.from($('tabs').children).forEach((n,i)=>n.classList.toggle('active',tab===i));
  $('filters').hidden=tab!==0;
  $('pager').hidden=tab!==0 || !!order;
  $('state').disabled=!!order;
  $('prev').disabled=!offset;
  const count=counts[$('state').value]??Object.values(counts).reduce((a,b)=>a+b,0);
  $('next').disabled=offset+100>=count;
  $('page').textContent='第 '+(1+offset/100)+' 页 · 共 '+count+' 条';
  const titles=[
    ['任务 / 订单','状态','执行 / 重放','预计执行 / 更新时间','耗时','Worker / 详情','Trace ID','操作'],
    ['任务','状态','间隔','上次开始','下次预计','处理数','耗时','详情','Trace ID'],
    ['JetStream 消费者','待投递','待确认（含延迟）','重投递中'],
    ['实例','队列','并发','最近心跳'],['时间 / 操作人 / 操作 / 目标']
  ][tab];
  const h=el('tr');h.append(...titles.map(t=>el('th',t)));$('head').replaceChildren(h);
  $('rows').replaceChildren();
  if(tab===0)for(const r of s.runs){
    const next=['retrying','pending'].includes(r.state)?r.next:r.dueAt;
    row(detail(r.name,r.ref),badge(r),r.attempt+' / '+r.replays,detail(time(next),time(r.updatedAt)),
      r.state==='running'?span(Math.max(0,Date.parse(view.now)-Date.parse(r.startedAt))):r.attempt?span(r.durationMs):'—',
      detail(r.worker||'—',r.error),trace(r.traceId),retry(r));
  }
  if(tab===1)for(const {last:r,intervalMs} of Object.values(s.schedules)){
    row(r.name,badge(r),span(intervalMs),time(r.startedAt),time(r.next),r.processed,span(r.durationMs),detail(r.worker,r.error),trace(r.traceId));
  }
  if(tab===2)for(const [name,d] of Object.entries(depths))row(name,d?.pending,d?.unacked,d?.redelivered);
  if(tab===3)for(const w of s.workers)row(w.id,w.queue,w.concurrency,time(w.seen));
  if(tab===4)for(const line of s.audit||[])row(line);
  if(!$('rows').children.length)row('暂无记录');
}
async function api(path,method='GET'){
  const resp=await fetch('/api/'+path,{method,headers:{Authorization:'Bearer '+token},cache:'no-store',redirect:'error'});
  if(!resp.ok)throw Error(({401:'令牌无效，请重新登录',409:'任务状态已变化或队列已暂停',404:'记录已过期'})[resp.status]||'操作失败，请检查服务状态');
  if(method==='GET')return resp.json();
}
async function refresh(){
  if(!token || saving)return;
  const request=++generation;
  try{
    const result=await api('overview?'+new URLSearchParams({state:$('state').value,offset,order}));
    if(request!==generation)return;
    view=result;render();message('');
    $('login').hidden=true;$('console').hidden=false;$('token').value='';
  }catch(e){
    if(request!==generation)return;
    if(!view || e.message.includes('令牌'))logout();
    else $('live').textContent='刷新失败 · 显示上次数据';
    message(e.message);
  }
}
async function control(path,prompt,b){
  if(saving || !confirm(prompt))return;
  saving=true;generation++;b.disabled=true;
  let failure='';
  try{await api(path,'POST');}catch(e){failure=e.message;}
  finally{saving=false;b.disabled=false;await refresh();if(failure)message(failure);}
}
function logout(){
  generation++;token='';view=null;offset=0;order='';
  $('login').hidden=false;$('console').hidden=true;
  $('token').value='';$('order').value='';$('rows').replaceChildren();$('live').textContent='控制台';
}
tabs.forEach((t,i)=>{const b=el('button',t);b.onclick=()=>{tab=i;render();};$('tabs').append(b);});
for(const [k,v] of Object.entries(labels))$('state').add(new Option(v,k));
$('login').onsubmit=e=>{e.preventDefault();token=$('token').value;refresh();};
$('logout').onclick=logout;
$('refresh').onclick=refresh;
$('toggle').onclick=()=>control(view.paused?'resume':'pause',view.paused?'恢复关单队列？':'暂停关单队列？已开始的任务会继续运行。',$('toggle'));
$('state').onchange=()=>{offset=0;refresh();};
$('prev').onclick=()=>{offset=Math.max(0,offset-100);refresh();};
$('next').onclick=()=>{offset+=100;refresh();};
$('search').onsubmit=e=>{e.preventDefault();offset=0;order=$('order').value.trim();refresh();};
$('order').oninput=()=>{if(!$('order').value&&order){order='';refresh();}};
setInterval(()=>{if(view&&!document.hidden)refresh();},5000);
