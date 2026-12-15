/* Riwayat nama packer (dipakai halaman Print Resi dan Gaji). Disimpan di perangkat ini.
   Tiap kolom nama packer diberi atribut data-nama; saat diklik muncul daftar nama yang pernah dipakai,
   tiap nama punya tombol × untuk dihapus dari riwayat (mis. karyawan yang sudah keluar). */
(function(){
 const KEY='pk-hist';
 const canon=s=>String(s||'').trim().replace(/\s+/g,' ').toUpperCase();
 const read=()=>{try{const a=JSON.parse(localStorage.getItem(KEY));return Array.isArray(a)?a:null;}catch(e){return null;}};
 const write=a=>{try{localStorage.setItem(KEY,JSON.stringify(a));}catch(e){}};
 const sortId=a=>a.sort((x,y)=>x.localeCompare(y,'id'));
 function list(){
  let a=read();
  if(a===null){   /* pertama kali: ambil dari catatan gaji yang sudah ada */
   try{
    const c=JSON.parse(localStorage.getItem('gj-cache'))||[];
    a=sortId([...new Set(c.map(e=>canon(e.packer)).filter(Boolean))]);
    if(a.length)write(a);
   }catch(e){a=[];}
  }
  return a;
 }
 function add(names){
  const a=list().slice();let ch=false;
  names.map(canon).filter(Boolean).forEach(n=>{if(!a.includes(n)){a.push(n);ch=true;}});
  if(ch)write(sortId(a));
 }
 const remove=n=>write(list().filter(x=>x!==canon(n)));
 function rename(o,n){o=canon(o);n=canon(n);write(sortId([...new Set(list().map(x=>x===o?n:x).concat(n))]));}
 window.PkHist={list,add,remove,rename,canon};

 const st=document.createElement('style');
 st.textContent='.pkh{position:fixed;z-index:100;background:#fff;border:1px solid #dadce0;border-radius:10px;box-shadow:0 8px 24px rgba(0,0,0,.18);overflow-y:auto;padding:4px;font:400 15px system-ui,Roboto,Arial,sans-serif;color:#202124}'+
  '.pkh div{display:flex;align-items:center;border-radius:8px}.pkh div.on,.pkh div:hover{background:#eef3fd}'+
  '.pkh span{flex:1;padding:11px 12px;cursor:pointer;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}'+
  '.pkh button{flex:none;width:40px;height:40px;border:0;background:none;color:#80868b;font-size:22px;line-height:1;border-radius:8px;cursor:pointer}'+
  '.pkh button:hover{color:#c5221f;background:#fce8e6}';
 document.head.appendChild(st);

 let box=null,inp=null,act=-1,items=[];
 const close=()=>{if(box){box.remove();box=null;}inp=null;act=-1;};
 function place(){
  if(!box||!inp||!document.contains(inp))return close();
  const r=inp.getBoundingClientRect(),vh=window.innerHeight,bawah=vh-r.bottom-12,atas=r.top-12,naik=bawah<160&&atas>bawah,mh=Math.max(100,Math.min(260,naik?atas:bawah));
  box.style.left=r.left+'px';box.style.width=r.width+'px';box.style.maxHeight=mh+'px';
  box.style.top=naik?'auto':(r.bottom+4)+'px';box.style.bottom=naik?(vh-r.top+4)+'px':'auto';
 }
 function draw(){
  if(!inp)return;
  const q=inp.value.trim().toUpperCase();
  items=list().filter(n=>!q||n.includes(q));
  if(!items.length||(items.length===1&&items[0]===canon(inp.value))){if(box){box.remove();box=null;}return;}
  if(!box){box=document.createElement('div');box.className='pkh';box.setAttribute('role','listbox');
   box.addEventListener('mousedown',e=>e.preventDefault());   /* kolom tetap fokus */
   box.addEventListener('click',e=>{
    const row=e.target.closest('div[data-n]');if(!row)return;
    const n=row.dataset.n;
    if(e.target.closest('button')){remove(n);draw();return;}
    pick(n);
   });
   document.body.appendChild(box);}
  if(act>=items.length)act=-1;
  box.innerHTML=items.map((n,i)=>`<div data-n="${n.replace(/"/g,'&quot;')}" class="${i===act?'on':''}" role="option"><span>${n.replace(/&/g,'&amp;').replace(/</g,'&lt;')}</span><button type="button" title="Hapus dari riwayat" aria-label="Hapus ${n.replace(/"/g,'')} dari riwayat">\u00d7</button></div>`).join('');
  place();
 }
 function pick(n){const i=inp;i.value=n;i.dispatchEvent(new Event('input',{bubbles:true}));close();i.focus();}
 const ok=t=>t&&t.matches&&t.matches('input[data-nama]');
 document.addEventListener('focusin',e=>{if(ok(e.target)){inp=e.target;act=-1;draw();}});
 document.addEventListener('click',e=>{if(ok(e.target)&&!box){inp=e.target;draw();}});
 document.addEventListener('input',e=>{if(ok(e.target)){inp=e.target;act=-1;draw();}});
 document.addEventListener('mousedown',e=>{if(box&&!box.contains(e.target)&&e.target!==inp)close();});
 document.addEventListener('focusout',e=>{if(ok(e.target))setTimeout(()=>{if(inp===e.target&&document.activeElement!==e.target)close();},120);});
 document.addEventListener('keydown',e=>{
  if(!box||!ok(e.target))return;
  if(e.key==='ArrowDown'||e.key==='ArrowUp'){e.preventDefault();act=(act+(e.key==='ArrowDown'?1:-1)+items.length+1)%(items.length+1)-(0);if(act>=items.length)act=-1;draw();}
  else if(e.key==='Enter'&&act>=0){e.preventDefault();pick(items[act]);}
  else if(e.key==='Escape')close();
 },true);
 window.addEventListener('scroll',e=>{if(box&&!box.contains(e.target))place();},true);
 window.addEventListener('resize',place);
})();
