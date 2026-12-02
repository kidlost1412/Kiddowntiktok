const $=id=>document.getElementById(id);
const paths={download:'M12 3v12m-4-4 4 4 4-4M4 16v4h16v-4',grid:'M4 4h6v6H4zM14 4h6v6h-6zM4 14h6v6H4zM14 14h6v6h-6z',folder:'M3 7h7l2 2h9v10H3z',link:'M10 13a4 4 0 0 0 6 0l2-2a4 4 0 0 0-6-6l-1 1m2 5a4 4 0 0 0-6 0l-2 2a4 4 0 0 0 6 6l1-1',file:'M6 3h8l4 4v14H6zM14 3v5h4M9 12h6m-6 4h6',list:'M9 6h11M9 12h11M9 18h11M4 6h1m-1 6h1m-1 6h1',play:'M8 5v14l12-7z',pause:'M8 5h2v14H8zM14 5h2v14h-2z',retry:'M20 11a8 8 0 1 0-2 6m2-11v5h-5',copy:'M8 8h12v12H8zM16 8V4H4v12h4',close:'m6 6 12 12M18 6 6 18',sun:'M12 2v2m0 16v2M2 12h2m16 0h2M5 5l2 2m10 10 2 2m0-14-2 2M7 17l-2 2m11-5a4 4 0 1 1-8 0 4 4 0 0 1 8 0z',moon:'M20 15a8 8 0 0 1-11-11 8.5 8.5 0 1 0 11 11z'};
paths.trash='M4 7h16m-14 0 1 14h10l1-14M9 7V4h6v3m-5 4v6m4-6v6';
const icon=k=>'<svg viewBox="0 0 24 24" aria-hidden="true"><path d="'+paths[k]+'"/></svg>';
document.querySelectorAll('[data-icon]').forEach(n=>n.outerHTML=icon(n.dataset.icon));
const links=$('links'), player=$('player'), video=$('video'), zone=$('dropZone');
let state={},tab='queue',rows=[],library=[],libraryRev=-1,loadingLibrary=false,polling=false,starting=false,stopping=false,dragDepth=0,confirmAction;
let trashView=false,trashItems=[],libraryPage=0,libraryRefreshPending=false,inline=null,thumbObserver;
const pageSize=12;
let playingPath='',mediaURL='',mediaStatus='',lastInput='',preparing=false;
const labels={waiting:'Đang chờ',active:'Đang tải',done:'Đã tải',skipped:'Đã có',error:'Lỗi',cancelled:'Đã dừng'};
function theme(value,save=false){
 document.documentElement.dataset.theme=value;
 if(save)send('themeSetting',value);
 $('theme').innerHTML=icon(value==='light'?'moon':'sun')+'<span>'+(value==='light'?'Giao diện tối':'Giao diện sáng')+'</span>';
}
theme('light');
$('theme').onclick=()=>theme(document.documentElement.dataset.theme==='dark'?'light':'dark',true);
async function call(name,...args){
 $('problem').textContent='';
 try{return await window[name](...args)}catch(e){$('problem').textContent=e?.message||String(e);throw e}
}
function send(name,...args){return call(name,...args).then(refresh).catch(()=>{})}
const busy=()=>state.running||state.busy||starting;
function count(){
 const total=new Set(links.value.split(/\r?\n/).map(s=>s.trim()).filter(s=>s&&!s.startsWith('#'))).size;
 $('inputCount').textContent=total+' link';$('startBtn').disabled=!!busy()||!total;
 return total;
}
links.oninput=count;
function add(text){links.value=[links.value.trim(),text.trim()].filter(Boolean).join('\n');count()}
async function files(list){
 for(const file of list){
  if(!/\.txt$/i.test(file.name)||file.size>1000000){$('problem').textContent='Chỉ nhận file TXT tối đa 1 MB.';continue}
  try{add(await file.text())}catch{$('problem').textContent='Không đọc được file TXT.'}
 }
}
zone.ondragenter=e=>{e.preventDefault();dragDepth++;zone.classList.add('over')};
zone.ondragover=e=>{e.preventDefault();e.dataTransfer.dropEffect='copy'};
zone.ondragleave=()=>{if(--dragDepth<=0){dragDepth=0;zone.classList.remove('over')}};
zone.ondrop=e=>{e.preventDefault();dragDepth=0;zone.classList.remove('over');const d=e.dataTransfer;if(d.files.length)files(d.files);else add(d.getData('text/uri-list')||d.getData('text/plain'))};
document.addEventListener('dragover',e=>e.preventDefault());
document.addEventListener('drop',e=>e.preventDefault());
$('file').onchange=e=>{files([...e.target.files]);e.target.value=''};
$('importBtn').onclick=()=>$('file').click();
$('clearBtn').onclick=()=>{links.value='';count();links.focus()};
function confirm(text,fn){confirmAction=fn;$('confirmText').textContent=text;$('confirm').showModal()}
$('cancelConfirm').onclick=()=>$('confirm').close();
$('acceptConfirm').onclick=()=>{$('confirm').close();confirmAction?.()};
async function start(confirmed=false){
 if(busy()||!count())return;
 if(!confirmed&&links.value!==lastInput&&state.jobs?.some(j=>['waiting','cancelled','error'].includes(j.status))){
  confirm('Lượt tải mới sẽ thay hàng đợi đang dở. Anh có thể bấm Tiếp tục để giữ hàng đợi cũ.',()=>start(true));return;
 }
 starting=true;count();
 try{await call('startBatch',links.value);lastInput=links.value;await refresh()}catch{}finally{starting=false;count()}
}
$('startBtn').onclick=()=>start();
$('pauseBtn').onclick=()=>{stopping=true;$('pauseBtn').disabled=true;send('stopBatch')};
$('resumeBtn').onclick=()=>send('resumeBatch',false);
$('retryBtn').onclick=()=>send('resumeBatch',true);
$('folderBtn').onclick=()=>send('chooseFolder');
$('openFolderBtn').onclick=()=>send('openFolder');
$('groupToggle').onchange=e=>call('groupSetting',e.target.checked).then(refresh).catch(()=>{e.target.checked=!!state.group});
async function changeTransferSettings(){
 try{await call('transferSettings',Number($('workers').value),$('sourceMode').value==='direct');await refresh()}
 catch{$('workers').value=String(state.workers||2);$('sourceMode').value=state.directOnly?'direct':'auto'}
}
$('workers').onchange=changeTransferSettings;
$('sourceMode').onchange=changeTransferSettings;
const toolText={accounts:'Di chuyển các MP4 nhận diện được vào đúng thư mục từng tài khoản?',collect:'Di chuyển thư mục chứa video vào Thu-muc-tai-khoan?',export:'Sao chép toàn bộ MP4 vào Tat-ca-MP4 và giữ các bản gốc?'};
document.querySelectorAll('[data-mode]').forEach(b=>b.onclick=()=>confirm(toolText[b.dataset.mode],()=>send('organize',b.dataset.mode)));
document.querySelectorAll('[data-tab]').forEach(b=>b.onclick=()=>{
 tab=b.dataset.tab;
 if(tab!=='library'&&inline)stopInline();
 for(const el of document.querySelectorAll('[data-tab]'))el.removeAttribute('aria-current');b.setAttribute('aria-current','page');
 $('queueView').hidden=tab!=='queue';$('libraryView').hidden=tab!=='library';
 $('headline').textContent=tab==='queue'?'Tải video hàng loạt':'Thư viện video';
 $('subtitle').textContent=tab==='queue'?'Quản lý lượt tải TikTok và lưu video MP4.':'Xem và sắp xếp các MP4 trên máy.';
 if(tab==='library')loadLibrary();
});
const basename=s=>s.split(/[\\/]/).pop();
function row(){
 const el=document.createElement('div');el.className='row';
 el.innerHTML='<div class="min"><div class="title"></div><div class="detail"></div></div><div class="actions"><span class="badge"></span><button aria-label="Xem video">'+icon('play')+' Xem</button><button class="retryOne" aria-label="Thử lại link này" hidden>'+icon('retry')+' Thử lại</button></div>';
 return {el,title:el.querySelector('.title'),detail:el.querySelector('.detail'),badge:el.querySelector('.badge'),button:el.querySelector('button'),retry:el.querySelector('.retryOne')};
}
function render(s){
 const first=state.revision===undefined;if(!first&&s.revision===state.revision)return;
 state=s;const jobs=s.jobs||[];
 if(first&&jobs.length&&!links.value){links.value=jobs.map(j=>j.link).join('\n');lastInput=links.value}
 if(s.theme&&document.documentElement.dataset.theme!==s.theme)theme(s.theme);
 if(!s.running)stopping=false;
 const totals={};for(const j of jobs)totals[j.status]=(totals[j.status]||0)+1;
 const active=totals.active||0;const done=totals.done||0,skipped=totals.skipped||0,error=totals.error||0,pending=(totals.waiting||0)+(totals.cancelled||0),complete=done+skipped+error;
 $('total').textContent=jobs.length;$('done').textContent=done;$('skipped').textContent=skipped;$('failed').textContent=error;
 $('summary').textContent=s.running?(stopping?'Đang dừng…':'Đang xử lý '+active+' · '+complete+'/'+jobs.length):pending?pending+' link còn chờ':jobs.length?complete+'/'+jobs.length+' đã xử lý':'Sẵn sàng';
 $('progress').max=jobs.length||1;$('progress').value=complete;
 $('pauseBtn').hidden=!s.running;$('pauseBtn').disabled=stopping;
 $('resumeBtn').hidden=s.running||!pending;$('retryBtn').hidden=s.running||!error;$('retryBtn').lastChild.textContent=pending?' Tiếp tục và thử lỗi':' Thử lại link lỗi';$('resumeBtn').disabled=!!s.busy;$('retryBtn').disabled=!!s.busy;
 $('folderBtn').disabled=!!busy();$('groupToggle').disabled=!!busy();$('groupToggle').checked=!!s.group;
 $('workers').disabled=!!busy();$('sourceMode').disabled=!!busy();
 $('workers').value=String(s.workers||2);$('sourceMode').value=s.directOnly?'direct':'auto';
 $('folderPath').textContent=s.folder;$('folderPath').title=s.folder;
 for(const b of document.querySelectorAll('[data-mode]'))b.disabled=!!busy();
 $('notice').textContent=s.busy==='folder'?'Đang chọn thư mục…':s.busy?'Đang sắp xếp thư viện…':s.notice||'';if(s.warning)$('problem').textContent=s.warning;
 $('queueEmpty').hidden=!!jobs.length;
 jobs.forEach((job,i)=>{
  let r=rows[i];if(!r){r=row();rows.push(r);$('queueList').append(r.el)}
  const key=JSON.stringify(job)+String(s.running)+String(s.busy);if(key===r.key)return;r.key=key;
  r.title.textContent=job.link.replace(/^https:\/\/www\.tiktok\.com\//,'');r.title.title=job.link;
  const sizes=job.bytes>0?(job.bytes/1048576).toFixed(1)+' MB'+(job.totalBytes>0?' / '+(job.totalBytes/1048576).toFixed(1)+' MB':''):'';
  const percent=job.status==='active'&&job.totalBytes>0?Math.min(99,Math.floor((job.bytes||0)/job.totalBytes*100)):null;
  r.detail.textContent=[job.error|| (job.status==='active'?sizes:job.path?basename(job.path):''),job.source,job.quality].filter(Boolean).join(' · ');
  r.badge.textContent=percent===null?labels[job.status]:percent+'%';r.badge.className='badge '+job.status;r.button.hidden=!job.path;r.button.onclick=()=>openVideo(job.path);r.retry.hidden=job.status!=='error';r.retry.disabled=!!(s.running||s.busy);r.retry.onclick=()=>send('retryOne',i);
 });
 while(rows.length>jobs.length)rows.pop().el.remove();
 count();
 if(tab==='library'&&s.libraryRevision!==libraryRev){if(inline)libraryRefreshPending=true;else loadLibrary()}
 for(const button of document.querySelectorAll('[data-library-mutation]'))button.disabled=!!busy();
}
async function loadLibrary(force=false){
 if(loadingLibrary)return;
 if(inline&&!force){libraryRefreshPending=true;return}
 if(inline)stopInline(false);
 loadingLibrary=true;const revision=state.libraryRevision;
 try{
  const requestedTrash=trashView;
  const items=await call(requestedTrash?'listTrash':'library');
  if(requestedTrash!==trashView)return;
  if(trashView)trashItems=items;else library=items;
  libraryRev=revision;libraryRefreshPending=false;renderLibrary();
 }catch{}finally{loadingLibrary=false}
}
const namedButton=(label,glyph,cls='')=>{
 const button=document.createElement('button');button.className=cls;button.innerHTML=icon(glyph);
 button.append(document.createTextNode(label));return button;
};
function libraryMessage(message,undo){
 const region=$('libraryFeedback');
 region.replaceChildren(document.createTextNode(message));
 if(undo){
  const btn=namedButton('Khôi phục','retry','ghost');
  btn.onclick=undo;region.append(' ',btn);
 }
}
async function restoreItem(id){
 try{await call('restoreVideo',id);libraryMessage('Đã khôi phục video.');await refresh();await loadLibrary(true)}catch{}
}
async function moveToTrash(v){
 if(inline)stopInline(false);
 try{
  const id=await call('trashVideo',v.path);
  libraryMessage('Đã chuyển video vào Thùng rác.',()=>restoreItem(id));
  await refresh();await loadLibrary(true);
 }catch{}
}
function renderLibrary(){
 const query=$('search').value.toLocaleLowerCase(), part=document.createDocumentFragment();
 const entries=(trashView?trashItems:library).filter(v=>(v.name+' '+(v.folder||v.original)).toLocaleLowerCase().includes(query));
 const pages=Math.max(1,Math.ceil(entries.length/pageSize));libraryPage=Math.min(libraryPage,pages-1);
 if(thumbObserver)thumbObserver.disconnect();
 thumbObserver=new IntersectionObserver(records=>{
  for(const record of records){
   if(!record.isIntersecting)continue;
   const img=record.target;thumbObserver.unobserve(img);
   if(typeof window.thumbnail!=='function')continue;
   window.thumbnail(img.dataset.path).then(url=>{if(img.isConnected)img.src=url}).catch(()=>{});
  }
 },{rootMargin:'80px 0px'});
 $('videoList').classList.toggle('trash-list',trashView);
 for(const v of entries.slice(libraryPage*pageSize,(libraryPage+1)*pageSize)){
  if(trashView){
   const r=row();r.badge.hidden=true;r.button.innerHTML=icon('retry')+' Khôi phục';
   r.button.setAttribute('aria-label','Khôi phục '+v.name);r.button.dataset.libraryMutation='';r.button.disabled=!!busy();
   r.button.onclick=()=>restoreItem(v.id);r.title.textContent=v.name;r.detail.textContent=v.original;part.append(r.el);
   continue;
  }
  const card=document.createElement('article');card.className='video-card';
  const frame=document.createElement('div');frame.className='video-frame';
  const img=document.createElement('img');img.alt='';img.dataset.path=v.path;img.onerror=()=>{img.hidden=true};
  const play=namedButton('Phát','play','play-over');play.setAttribute('aria-label','Phát tại chỗ '+v.name);
  const playing=document.createElement('div');playing.className='inline-view';playing.hidden=true;
  const message=document.createElement('span');message.className='inline-message';
  const compat=namedButton('Phát tương thích','retry','ghost');compat.hidden=true;
  playing.append(message,compat);frame.append(img,play,playing);
  const title=document.createElement('div');title.className='title';title.textContent=v.name;title.title=v.name;
  const detail=document.createElement('div');detail.className='detail';detail.textContent=(v.folder==='.'?'Thư mục lưu':v.folder)+' · '+(v.size/1048576).toFixed(1)+' MB';
  const controls=document.createElement('div');controls.className='card-actions';
  const close=namedButton('Đóng video','close','ghost');close.hidden=true;
  const remove=namedButton('Xóa','trash','ghost danger');remove.setAttribute('aria-label','Xóa '+v.name);remove.dataset.libraryMutation='';remove.disabled=!!busy();
  controls.append(close,remove);card.append(frame,title,detail,controls);part.append(card);
  play.onclick=()=>openInline(v.path,{playing,message,compat,play,img,close});
  close.onclick=()=>stopInline();
  compat.onclick=convertVideo;
  remove.onclick=()=>moveToTrash(v);
  thumbObserver.observe(img);
 }
 $('videoList').replaceChildren(part);$('libraryEmpty').hidden=entries.length>0;
 $('libraryEmpty').textContent=trashView?'Thùng rác trống hoặc không có kết quả phù hợp.':'Không có MP4 phù hợp.';
 $('libraryPager').hidden=pages<=1;$('pageText').textContent='Trang '+(libraryPage+1)+' / '+pages;
 $('prevVideo').disabled=libraryPage===0;$('nextVideo').disabled=libraryPage>=pages-1;
}
$('refreshBtn').onclick=()=>loadLibrary(true);
$('search').oninput=()=>{if(inline)stopInline(false);libraryPage=0;renderLibrary()};
$('prevVideo').onclick=()=>{if(inline)stopInline(false);libraryPage--;renderLibrary()};
$('nextVideo').onclick=()=>{if(inline)stopInline(false);libraryPage++;renderLibrary()};
$('trashToggle').onclick=async()=>{
 if(loadingLibrary)return;
 if(inline)stopInline(false);
 trashView=!trashView;libraryPage=0;libraryMessage('');
 $('libraryHeading').textContent=trashView?'Thùng rác':'Video trong thư viện';
 $('trashToggle').innerHTML=icon(trashView?'grid':'trash')+(trashView?' Thư viện':' Thùng rác');
 await loadLibrary(true);
};
const modalStage=video.parentElement;
function viewer(){
 if(inline)return {message:inline.message,compat:inline.compat};
 if(player.open)return {message:$('playerMessage'),compat:$('compatBtn')};
 return null;
}
function status(text){
 const surface=viewer();if(!surface)return;
 surface.message.textContent=text;surface.message.hidden=false;video.hidden=true;
}
function resetVideo(){video.pause();video.removeAttribute('src');video.load();video.hidden=true}
function stopInline(reload=true){
 if(!inline)return;
 const previous=inline;inline=null;playingPath='';mediaURL='';
 resetVideo();modalStage.prepend(video);
 previous.playing.hidden=true;previous.close.hidden=true;previous.play.hidden=false;
 if(previous.img.src&&previous.img.complete&&previous.img.naturalWidth)previous.img.hidden=false;
 send('stopPlayback');
 if(reload&&libraryRefreshPending){libraryRefreshPending=false;loadLibrary(true)}
}
async function connectPlayback(path){
 playingPath=path;mediaURL='';mediaStatus='';preparing=true;
 status('Đang mở video…');viewer().compat.hidden=true;
 try{await call('play',path);preparing=false;await syncPlayer()}catch{preparing=false;status($('problem').textContent)}
}
async function openInline(path,surface){
 if(inline)stopInline(false);
 inline=surface;surface.play.hidden=true;surface.img.hidden=true;surface.playing.hidden=false;surface.close.hidden=false;
 surface.playing.prepend(video);
 await connectPlayback(path);
}
async function openVideo(path){
 if(inline)stopInline(false);
 $('playerTitle').textContent=basename(path);
 if(!player.open)player.showModal();
 await connectPlayback(path);
}
$('closePlayer').onclick=()=>player.close();
player.onclose=()=>{playingPath='';resetVideo();send('stopPlayback')};
$('compatBtn').onclick=convertVideo;
async function convertVideo(){
 const surface=viewer();if(!surface||!playingPath)return;
 surface.compat.hidden=true;status('Đang tạo bản xem tương thích…');
 try{await call('compatiblePlayback',playingPath);await syncPlayer()}catch{status($('problem').textContent);surface.compat.hidden=false}
}
video.onerror=()=>{
 const surface=viewer();if(!surface||!video.getAttribute('src'))return;
 status(mediaStatus==='converted'?'Không phát được bản xem tương thích.':'Máy này cần chế độ xem tương thích cho video gốc.');
 surface.compat.hidden=mediaStatus==='converted';
};
async function syncPlayer(){
 if(!viewer()||preparing)return;
 const s=await window.playerState(), surface=viewer();if(!surface)return;mediaStatus=s.status;
 if(s.status==='encoding'){status('Đang tạo bản xem tương thích…');return}
 if(s.status==='error'){status(s.error);surface.compat.hidden=false;return}
 if(s.url&&s.url!==mediaURL){
  mediaURL=s.url;video.src=s.url;video.hidden=false;surface.message.hidden=true;surface.compat.hidden=s.status==='converted';
  if(inline)video.play().catch(()=>{});
 }
}
async function refresh(){
 if(polling||typeof window.snapshot!=='function')return;
 polling=true;try{render(await window.snapshot());await syncPlayer()}catch{}finally{polling=false}
}
count();refresh();setInterval(refresh,450);
