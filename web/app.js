import {makeRenderer} from "./scene.js";

const $ = (id) => document.getElementById(id);
const show=(id,on)=>$(id).classList.toggle("hidden",!on);
const text=(id,value)=>{if($(id).textContent!==String(value)) $(id).textContent=value;};
const port=27182;
const path="/_yard/";
const names={pulse:"Pulse",scatter:"Scatter",rail:"Rail"};
const teams=["Unassigned","Amber","Teal"];
const controls=new Set();
const actions=[];
let session=null, state=null, me=null, stateAt=0;
let lastShot=0, recoilAt=-1000, hitAt=-1000, damageAt=-1000;
let renderer, arena, timer, scoreboard=false, holding=false, tap=false;
let selected="pulse", activeWeapon="pulse", moving=0, step=0;
let targetConfig, settingsPending=0, listKey="", inviteKey="", feedKey="";
let pendingDeploy=false, connectionLost=false, misses=0;
let audioContext;
const aim={yaw:0,pitch:0};
const position={x:0,z:0};
const avatars=new Map();
const canvas=$("view");
const local=location.hostname==="127.0.0.1" || location.hostname==="localhost";
let hostSecret=local?(new URLSearchParams(location.hash.slice(1)).get("host")||getStorage("yard-admin")):"";
if(hostSecret&&local){
  setStorage("yard-admin",hostSecret);
  if(location.hash) history.replaceState(null,"",location.pathname+location.search);
  text("entry-label","WINDOWS LAN HOST");
  text("entry-intro","Open your lobby and share its join code.");
  show("code-label",false);
  $("code").required=false;
  $("join").firstElementChild.textContent="Open lobby";
}
$("name").value=getStorage("yard-name");
const prefilled=new URLSearchParams(location.search).get("join");
if(prefilled) $("code").value=prefilled.slice(0,8).toUpperCase();
else if(location.protocol==="http:"&&isLan(location.hostname)) {
  $("code").value=location.hostname.split(".").map(n=>Number(n).toString(16).padStart(2,"0")).join("").toUpperCase();
}

function getStorage(key){try{return sessionStorage.getItem(key)||"";}catch{return "";}}
function setStorage(key,value){try{sessionStorage.setItem(key,value);}catch{/* Storage is optional. */}}
function isLan(host){
  const parts=host.split(".").map(Number);
  if(parts.length!==4||parts.some(p=>!Number.isInteger(p)||p<0||p>255)) return false;
  const [a,b]=parts;
  return a===10||a===127||a===192&&b===168||a===172&&b>=16&&b<=31||a===169&&b===254||a===100&&b>=64&&b<=127;
}
function decode(code){
  if(!/^[0-9a-f]{8}$/i.test(code)) throw new Error("Enter the 8-character join code from the host.");
  const host=code.match(/../g).map(pair=>parseInt(pair,16)).join(".");
  if(!isLan(host)) throw new Error("That code does not point to a supported LAN address.");
  return host;
}
function make(tag,value,css=""){
  const el=document.createElement(tag);
  el.textContent=value;
  if(css) el.className=css;
  return el;
}

async function post(endpoint,route,body,wait=4000){
  const request={method:"POST",body:JSON.stringify(body),cache:"no-store",credentials:"omit",signal:AbortSignal.timeout(wait)};
  if(endpoint!==location.origin&&location.protocol==="https:"){
    request.targetAddressSpace=endpoint.startsWith("http://127.")?"loopback":"local";
  }
  const response=await fetch(endpoint+path+route,request);
  const json=await response.json();
  if(!response.ok){
    const error=new Error(json.error||"The host could not process the request.");
    error.fromHost=true;
    error.status=response.status;
    throw error;
  }
  return json;
}

$("join-form").addEventListener("submit",async event=>{
  event.preventDefault();
  if($("join").disabled) return;
  const name=$("name").value.trim();
  let endpoint=location.origin;
  text("entry-error","");
  try {
    if(!renderer) throw new Error("The arena is still loading or WebGL is unavailable.");
    if(!hostSecret){
      const ip=decode($("code").value.trim());
      if(location.protocol!=="http:"||ip!==location.hostname) endpoint="http://"+ip+":"+port;
    }
    $("join").disabled=true;
    $("join").firstElementChild.textContent="Connecting…";
    const result=await post(endpoint,"join",{name,admin:hostSecret});
    session={endpoint,token:result.token,id:result.id};
    setStorage("yard-name",name);
    text("connection","LAN connected");
    show("leave",true);
    misses=0;
    applyState(result);
    schedule(0);
  }catch(error){
    text("entry-error",error.fromHost?error.message:
      error instanceof TypeError||error.name==="TimeoutError"
        ?"Couldn’t reach the host. Check the code and allow local network access if your browser asks."
        :error.message);
  }finally{
    $("join").disabled=false;
    $("join").firstElementChild.textContent=hostSecret?"Open lobby":"Join lobby";
  }
});
$("code").addEventListener("input",event=>{event.target.value=event.target.value.replace(/[^0-9a-f]/gi,"").toUpperCase();});
$("leave").addEventListener("click",()=>leave());
window.addEventListener("pagehide",()=>{
  if(!session) return;
  const {endpoint,token}=session;
  void fetch(endpoint+path+"poll",{
    method:"POST",body:JSON.stringify({token,action:{type:"leave"}}),keepalive:true,
    targetAddressSpace:endpoint.startsWith("http://127.")?"loopback":"local"
  }).catch(()=>{});
});

function leave(problem=""){
  const quitting=session;
  session=null;
  clearTimeout(timer);
  if(quitting&&!problem) void post(quitting.endpoint,"poll",{token:quitting.token,action:{type:"leave"}}).catch(()=>{});
  if(document.pointerLockElement===canvas) document.exitPointerLock();
  state=me=targetConfig=null;
  actions.length=0;
  lastShot=0;
  avatars.clear();
  settingsPending=0;
  pendingDeploy=connectionLost=false;
  listKey=inviteKey=feedKey="";
  clearInput();
  document.body.classList.remove("playing");
  show("entry",true);
  show("lobby",false);
  show("game",false);
  show("leave",false);
  show("invite",false);
  text("entry-error",problem);
  text("connection","LAN multiplayer");
}

function clearInput(){controls.clear();holding=tap=false;scoreboard=false;show("scoreboard",false);}
function input(){
  const canMove=document.pointerLockElement===canvas&&me?.alive&&!scoreboard;
  return {
    forward:canMove?Number(controls.has("KeyW"))-Number(controls.has("KeyS")):0,
    strafe:canMove?Number(controls.has("KeyD"))-Number(controls.has("KeyA")):0,
    yaw:aim.yaw,pitch:aim.pitch,fire:canMove&&(holding||tap)
  };
}
function send(action){
  if(!session) return;
  actions.push(action);
  schedule(0);
}
let busy=false;
function schedule(delay){clearTimeout(timer);timer=setTimeout(poll,delay);}
async function poll(){
  const current=session;
  if(!current||busy) return;
  busy=true;
  const command=actions.shift();
  const frame=input();
  tap=false;
  try{
    const result=await post(current.endpoint,"poll",{token:current.token,life:me?.life||0,input:frame,action:command});
    if(current!==session) return;
    misses=0;
    connectionLost=false;
    text("connection","LAN connected");
    applyState(result);
    if(result.error){
      text(state.stage==="lobby"?"lobby-status":"game-status",result.error);
      if(command?.type==="deploy"&&document.pointerLockElement===canvas) document.exitPointerLock();
    }else if(command) text("game-status","");
  }catch(error){
    if(current!==session) return;
    if(error.status===401){leave(error.message);return;}
    misses++;
    if(misses>=2){
      connectionLost=true;
      clearInput();
      if(document.pointerLockElement===canvas) document.exitPointerLock();
      text("connection","Host unavailable");
      text(state.stage==="lobby"?"lobby-status":"game-status","Host unavailable. Reconnecting…");
    }
  }finally{
    busy=false;
    if(current===session){
      if(command?.type==="settings") settingsPending=Math.max(0,settingsPending-1);
      if(command?.type==="deploy") pendingDeploy=false;
    }
    if(session) schedule(actions.length?0:misses?800:state.stage==="play"?30:420);
  }
}

function applyState(result){
  const previous=me, priorStage=state?.stage;
  state=result.state;
  stateAt=performance.now();
  me=state.players.find(p=>p.id===session.id);
  const changedLife=me?.alive&&(!previous?.alive||me.life!==previous.life||priorStage!=="play");
  if(changedLife){
    position.x=me.x;position.z=me.z;
    aim.yaw=me.yaw;aim.pitch=0;
    activeWeapon=me.weapon;
    holding=tap=false;
  }else if(me?.alive){
    position.x+=(me.x-position.x)*(Math.abs(me.x-position.x)>1.3?1:.26);
    position.z+=(me.z-position.z)*(Math.abs(me.z-position.z)>1.3?1:.26);
    if(previous?.alive&&me.hp<previous.hp) damageAt=stateAt;
  }
  if((state.stage!=="play"||previous?.alive&&!me?.alive)&&document.pointerLockElement===canvas) document.exitPointerLock();
  for(const shot of state.shots??[]){
    if(shot.id<=lastShot) continue;
    lastShot=shot.id;
    if(shot.by===session.id){
      recoilAt=stateAt;
      if(shot.hit) hitAt=stateAt;
      playSound(me?.weapon,shot.hit);
    }
  }
  for(const p of state.players){
    const mark=avatars.get(p.id);
    if(!mark||mark.life!==p.life) avatars.set(p.id,{...p});
    else {mark.next=p;}
  }
  for(const id of avatars.keys()) if(!state.players.some(p=>p.id===id)) avatars.delete(id);
  show("entry",false);
  show("lobby",state.stage==="lobby");
  show("game",state.stage!=="lobby");
  document.body.classList.toggle("playing",state.stage!=="lobby");
  if(state.stage==="lobby") renderLobby(result.codes??[]);
  if(state.stage==="end"&&priorStage!=="end"){scoreboard=false;show("scoreboard",false);}
  if(state.stage!=="lobby") renderGame();
}
function renderLobby(codes){
  show("invite",Boolean(me?.host&&codes.length));
  const newInviteKey=codes.map(code=>code.code).join("/");
  if(newInviteKey!==inviteKey){
    inviteKey=newInviteKey;
    $("invite-code").replaceChildren(...codes.map(item=>new Option(item.code+" · "+item.adapter,item.code)));
    for(const [i,option] of [...$("invite-code").options].entries()) option.dataset.ip=codes[i].ip;
    showAddress();
  }
  if(!settingsPending||!targetConfig) targetConfig={...state.settings};
  renderSettings();
  const key=JSON.stringify([targetConfig.mode,targetConfig.teams,me?.host,state.players.map(p=>[p.id,p.name,p.host,p.team])]);
  if(key!==listKey){
    listKey=key;
    $("roster").replaceChildren(...state.players.map(p=>{
      const row=make("li","");
      const label=make("span",p.name,"player-name");
      if(p.host) label.append(make("small","HOST","tag"));
      if(p.id===session.id) label.append(make("small","YOU","tag"));
      row.append(label);
      if(targetConfig.mode==="teams"&&targetConfig.teams==="manual"&&me?.host){
        const select=make("select","");
        select.setAttribute("aria-label","Team for "+p.name);
        teams.forEach((team,i)=>select.add(new Option(team,String(i))));
        select.value=String(p.team);
        select.addEventListener("change",()=>send({type:"team",player:p.id,team:Number(select.value)}));
        row.append(select);
      }else if(targetConfig.mode==="teams"&&p.team>0&&targetConfig.teams==="manual"){
        row.append(make("span",teams[p.team],p.team===1?"team-red":"team-blue"));
      }
      return row;
    }));
  }
  text("player-count",state.players.length+" / 16");
  show("start",Boolean(me?.host));
  const needsPlayers=state.players.length<2;
  const manual=targetConfig.mode==="teams"&&targetConfig.teams==="manual";
  const needsTeams=manual&&(!state.players.some(p=>p.team===1)||!state.players.some(p=>p.team===2)||state.players.some(p=>p.team===0));
  $("start").disabled=needsPlayers||needsTeams;
  const hint=needsPlayers?"Waiting for at least one more player.":me?.host
    ?needsTeams?"Assign every player and put at least one on each team.":""
    :"Waiting for the host to start.";
  text("lobby-status",hint);
}
function renderSettings(){
  const s=targetConfig;
  $("mode").value=s.mode;
  $("teams").value=s.teams;
  $("goal").value=s.goal;
  show("teams-field",s.mode==="teams");
  const minutes=s.goal==="time";
  if($("limit").dataset.unit!==s.goal){
    $("limit").dataset.unit=s.goal;
    const low=minutes?3:5,high=minutes?15:30;
    $("limit").replaceChildren(...Array.from({length:high-low+1},(_,i)=>new Option(String(i+low),String(i+low))));
  }
  $("limit").value=String(minutes?s.minutes:s.target);
  text("limit-label",minutes?"MINUTES":"BOUNTY");
  for(const select of $("settings").querySelectorAll("select")) select.disabled=!me?.host;
  text("rule-help",s.mode==="teams"
    ?"Team score adds each teammate’s bounty above 1. Friendly fire is off."
    :"Eliminations add the other player’s bounty to yours. Your bounty resets to 1 when you’re eliminated.");
}
$("settings").addEventListener("change",event=>{
  if(!targetConfig||!me?.host) return;
  const {id,value}=event.target;
  const key=id==="limit"?targetConfig.goal==="time"?"minutes":"target":id;
  targetConfig={...targetConfig,[key]:id==="limit"?Number(value):value};
  settingsPending++;
  renderSettings();
  send({type:"settings",settings:targetConfig});
});
$("settings").addEventListener("submit",event=>event.preventDefault());
$("start").addEventListener("click",()=>send({type:"start"}));
function showAddress(){
  const selected=$("invite-code").selectedOptions[0];
  if(selected) text("invite-address",selected.dataset.ip||"");
}
$("invite-code").addEventListener("change",showAddress);
$("copy").addEventListener("click",async()=>{
  try{await navigator.clipboard.writeText($("invite-code").value);text("copy","Copied");}
  catch{text("copy","Select code");$("invite-code").focus();}
  setTimeout(()=>text("copy","Copy"),1500);
});
function renderScores(){
  if(!state||!session) return;
  const players=[...state.players].sort((a,b)=>b.bounty-a.bounty||b.kills-a.kills||a.name.localeCompare(b.name));
  const rows=players.map(p=>{
    const tr=make("tr","");
    const label=make("td",p.name+(p.id===session.id?" · you":""),p.team===1?"team-red":p.team===2?"team-blue":"");
    tr.append(label,make("td",p.active?p.bounty:"—"),make("td",p.active?p.kills:"—"),make("td",p.active?p.deaths:"—"));
    return tr;
  });
  $("score-rows").replaceChildren(...rows);
}
function matchNow(){return state.now+Math.max(0,performance.now()-stateAt);}
function remaining(time){return Math.max(0,Math.ceil((time-matchNow())/1000));}
function renderGame(){
  const end=state.stage==="end", canPlay=Boolean(me?.active);
  const alive=!end&&canPlay&&me.alive;
  const locked=document.pointerLockElement===canvas;
  show("hud",alive&&locked);
  show("pause",alive&&!locked);
  show("deploy",!alive);
  show("loadout",!alive&&!end&&canPlay);
  show("deploy-button",!alive&&!end&&canPlay);
  show("next-round",end&&Boolean(me?.host));
  text("game-mode",state.settings.mode==="teams"?"TEAMS":"FREE-FOR-ALL");
  text("team-score",state.settings.mode==="teams"?"AMBER "+state.scores[0]+" · "+state.scores[1]+" TEAL":"");
  if(end){
    text("deploy-title",state.winner);
    text("deploy-description",me?.active?"Your bounty "+me.bounty+" · "+me.kills+" eliminations · "+me.deaths+" deaths":"The round has ended.");
  }else if(alive){
    text("health",me.hp);
    text("own-bounty",me.bounty);
    text("ammo",me.reloadAt?"…":me.ammo);
    text("hud-weapon",me.reloadAt?"RECHARGING":names[me.weapon].toUpperCase());
    if(connectionLost) text("pointer-status","Host unavailable. Reconnecting…");
    else if($("pointer-status").textContent.startsWith("Host unavailable")) text("pointer-status","");
  }else{
    text("deploy-title",canPlay?"Choose your weapon":"Round in progress");
    text("deploy-description",canPlay?"You are invincible for 5 seconds and can shoot after 3 seconds.":"You will be able to deploy in the next round.");
  }
  const currentFeed=JSON.stringify(state.feed);
  if(currentFeed!==feedKey){
    feedKey=currentFeed;
    $("kill-feed").replaceChildren(...(state.feed??[]).slice(-4).reverse().map(event=>{
      const row=make("div",event.by+" → "+event.victim+" ");
      row.append(make("b","+"+event.amount));
      return row;
    }));
  }
  if(scoreboard) renderScores();
}
function tickHud(now){
  const ends=state.ends;
  if(state.stage==="end") text("clock","ROUND OVER");
  else if(state.settings.goal==="time"){
    const seconds=remaining(ends);
    text("clock",Math.floor(seconds/60)+":"+String(seconds%60).padStart(2,"0"));
  }else text("clock","FIRST TO "+state.settings.target);
  if(me?.alive&&state.stage==="play"){
    const shield=remaining(me.spawned+5000),lockout=remaining(me.spawned+3000);
    text("protection",shield?"SHIELD "+shield+"s"+(lockout?"  ·  SHOOTING IN "+lockout+"s":""):"");
    $("crosshair").classList.toggle("confirm",now-hitAt<155);
    $("damage").style.opacity=String(Math.max(0,1-(now-damageAt)/380)*.7);
  }else if(me?.active&&state.stage==="play"){
    const seconds=remaining(me.deployAt);
    text("deploy-button",seconds?"Deploy in "+seconds+"s":"Deploy");
    $("deploy-button").disabled=seconds>0||pendingDeploy||connectionLost;
  }
}
function requestMouse(){
  if(connectionLost) return;
  text("pointer-status","");
  try{
    const request=canvas.requestPointerLock();
    if(request?.catch) void request.catch(()=>text("pointer-status","Mouse capture was blocked. Try the game in a full browser tab."));
  }catch{text("pointer-status","Mouse capture was blocked. Try the game in a full browser tab.");}
  try{
    audioContext??=new AudioContext();
    if(audioContext.state==="suspended") void audioContext.resume().catch(()=>{});
  }catch{/* Audio is optional. */}
}
$("loadout").addEventListener("click",event=>{
  const button=event.target.closest("[data-weapon]");
  if(!button) return;
  selected=button.dataset.weapon;
  for(const item of $("loadout").querySelectorAll("button")) item.setAttribute("aria-pressed",String(item===button));
});
$("deploy-button").addEventListener("click",()=>{
  if(!me?.active||me.alive||pendingDeploy||remaining(me.deployAt)) return;
  pendingDeploy=true;
  requestMouse();
  send({type:"deploy",weapon:selected});
});
$("resume").addEventListener("click",requestMouse);
$("next-round").addEventListener("click",()=>send({type:"lobby"}));
document.addEventListener("pointerlockchange",()=>{
  if(document.pointerLockElement!==canvas) clearInput();
  if(state?.stage==="play") renderGame();
});
document.addEventListener("pointerlockerror",()=>{
  text("pointer-status","Mouse capture was blocked. Try the game in a full browser tab.");
});
document.addEventListener("mousemove",event=>{
  if(document.pointerLockElement!==canvas||!me?.alive||scoreboard) return;
  aim.yaw=(aim.yaw+event.movementX*.0025)%(Math.PI*2);
  aim.pitch=Math.max(-1.46,Math.min(1.46,aim.pitch-event.movementY*.0025));
});
document.addEventListener("mousedown",event=>{
  if(event.button===0&&document.pointerLockElement===canvas&&me?.alive&&!scoreboard){holding=tap=true;}
});
document.addEventListener("mouseup",event=>{if(event.button===0) holding=false;});
document.addEventListener("keydown",event=>{
  if(!session||state?.stage==="lobby") return;
  if(event.code==="Tab"&&(document.pointerLockElement===canvas||state.stage==="end")){
    event.preventDefault();
    if(!scoreboard){
      scoreboard=true;
      holding=tap=false;
      renderScores();
      show("scoreboard",true);
    }
    return;
  }
  if(document.pointerLockElement!==canvas||!me?.alive||scoreboard) return;
  if(event.code==="KeyR"&&!event.repeat){send({type:"reload"});return;}
  if(["KeyW","KeyA","KeyS","KeyD"].includes(event.code)){
    controls.add(event.code);
    event.preventDefault();
  }
});
document.addEventListener("keyup",event=>{
  controls.delete(event.code);
  if(event.code==="Tab"&&scoreboard){scoreboard=false;show("scoreboard",false);}
});
window.addEventListener("blur",clearInput);

function playSound(weapon,hit){
  if(!audioContext||audioContext.state!=="running") return;
  const now=audioContext.currentTime;
  const osc=audioContext.createOscillator(),gain=audioContext.createGain();
  const pitch={pulse:117,scatter:73,rail:183}[weapon]??117;
  osc.type=hit?"sine":"triangle";
  osc.frequency.setValueAtTime(hit?330:pitch,now);
  osc.frequency.exponentialRampToValueAtTime(hit?210:pitch*.48,now+.082);
  gain.gain.setValueAtTime(.07,now);
  gain.gain.exponentialRampToValueAtTime(.002,now+.12);
  osc.connect(gain).connect(audioContext.destination);
  osc.start(now);osc.stop(now+.13);
}
function clear(x,z){
  if(Math.abs(x)>state.zone.x-.31||Math.abs(z)>state.zone.z-.31) return false;
  for(const b of arena.boxes) if(b.solid&&Math.abs(x-b.x)<b.w/2+.31&&Math.abs(z-b.z)<b.d/2+.31) return false;
  return true;
}
let lastFrame=0;
const reduceMotion=window.matchMedia("(prefers-reduced-motion: reduce)").matches;
function frame(now){
  const dt=Math.min(.05,(now-lastFrame)/1000);
  lastFrame=now;
  const firstPerson=state?.stage==="play"&&Boolean(me?.alive);
  const angle=reduceMotion?0:Math.sin(now/16000)*.025;
  const camera={x:14+angle*18,y:12,z:31,yaw:-.44+angle,pitch:-.14};
  if(firstPerson){
    const movement=input();
    const {forward,strafe}=movement;
    const length=Math.hypot(forward,strafe);
    const speed=7*dt/Math.max(1,length);
    const si=Math.sin(aim.yaw),co=Math.cos(aim.yaw);
    const x=position.x+(si*forward+co*strafe)*speed;
    const z=position.z+(-co*forward+si*strafe)*speed;
    if(clear(x,position.z)) position.x=x;
    if(clear(position.x,z)) position.z=z;
    moving+=(Math.min(1,length)-moving)*.15;
    step+=dt*13;
    camera.x=position.x;camera.z=position.z;camera.y=1.64;
    camera.yaw=aim.yaw;camera.pitch=aim.pitch;
  }
  for(const avatar of avatars.values()){
    if(!avatar.next) continue;
    const {x,z,yaw,alive,team,spawned}=avatar.next;
    const t=Math.min(1,dt*14);
    avatar.x+=(x-avatar.x)*t;avatar.z+=(z-avatar.z)*t;
    avatar.yaw+=Math.atan2(Math.sin(yaw-avatar.yaw),Math.cos(yaw-avatar.yaw))*t;
    avatar.alive=alive;avatar.team=team;avatar.spawned=spawned;
  }
  const active=state&&state.stage!=="lobby"?state:null;
  if(active) tickHud(now);
  renderer.render(camera,{state:active,players:avatars.values(),firstPerson,own:session?.id,weapon:activeWeapon,
    travel:reduceMotion?0:moving,step,recoil:Math.max(0,1-(now-recoilAt)/190),now:active?matchNow():0});
  requestAnimationFrame(frame);
}
try{
  const asset=await fetch(new URL("./arena.json",import.meta.url));
  if(!asset.ok) throw new Error("Could not load the Switchyard map.");
  arena=await asset.json();
  renderer=makeRenderer(canvas,arena);
  requestAnimationFrame(frame);
}catch(error){
  console.error(error);
  text("entry-error",error.message);
}
