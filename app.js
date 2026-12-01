import {firstPersonFov,makeRenderer} from "./scene.js?v=4";

const $ = (id) => document.getElementById(id);
const show=(id,on)=>$(id).classList.toggle("hidden",!on);
const text=(id,value)=>{if($(id).textContent!==String(value)) $(id).textContent=value;};
const port=27182;
const version=4;
const path="/_yard/";
const names={pulse:"Pulse",scatter:"Scatter",rail:"Rail",knife:"Knife"};
const weaponKeys=new Map([["1","pulse"],["2","scatter"],["3","rail"],["q","knife"]]);
const weaponCodes=new Map([
  ["Digit1","pulse"],["Digit2","scatter"],["Digit3","rail"],
  ["Numpad1","pulse"],["Numpad2","scatter"],["Numpad3","rail"]
]);
const scopeZooms={pulse:1.5,rail:2.5};
const movementKeys=new Set(["KeyW","KeyA","KeyS","KeyD","KeyC","ShiftLeft"]);
const sprintKeys=new Set(["ControlLeft","ControlRight","KeyX"]);
const teams=["Unassigned","Amber","Teal"];
const controls=new Set();
const arenas=new Map();
const actions=[];
let session=null, state=null, me=null, stateAt=0;
let lastShot=0, recoilAt=-1000, hitAt=-1000, damageAt=-1000;
let renderer, arena, timer, scoreboard=false, holding=false, tap=false;
let scoping=false, sprintToggled=false, jumpPressed=false, throwPressed=false;
let selected="pulse", activeWeapon="pulse", moving=0, step=0;
let targetConfig, settingsPending=0, listKey="", inviteKey="", feedKey="";
let pendingDeploy=false, connectionLost=false, misses=0;
let spectatorId=null;
let audioContext;
const aim={yaw:0,pitch:0};
const position={x:0,z:0};
const avatars=new Map();
let knives=new Map();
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
const query=new URLSearchParams(location.search);
const prefilled=query.get("c")||query.get("join");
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

function selectArena(id){
  const next=arenas.get(id)??arenas.values().next().value;
  if(arena===next) return;
  arena=next;
  renderer.setArena(arena);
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
    const result=await post(endpoint,"join",{name,admin:hostSecret,version});
    if(result.version!==version){
      void post(endpoint,"poll",{token:result.token,action:{type:"leave"}}).catch(()=>{});
      throw new Error("This host is running an older build. Ask the host to run the updated EXE.");
    }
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
  spectatorId=null;
  avatars.clear();
  knives.clear();
  settingsPending=0;
  pendingDeploy=connectionLost=false;
  listKey=inviteKey=feedKey="";
  clearInput();
  selectArena("switchyard");
  document.body.classList.remove("playing");
  show("entry",true);
  show("lobby",false);
  show("game",false);
  show("leave",false);
  show("invite",false);
  text("entry-error",problem);
  text("connection","LAN multiplayer");
}

function clearInput(){
  controls.clear();
  holding=tap=scoping=sprintToggled=jumpPressed=throwPressed=scoreboard=false;
  show("scoreboard",false);
}
function canChooseWeapon(){return state?.stage==="play"&&Boolean(me?.active);}
function canControl(){return canChooseWeapon()&&me.alive&&document.pointerLockElement===canvas&&!scoreboard;}
function canSpectate(){return state?.stage==="play"&&me&&!me.alive&&(!me.active||Boolean(me.killedBy));}
function spectatorTargets(){return state.players.filter(p=>p.active&&p.alive);}
function cycleSpectator(direction){
  if(!canSpectate()) return;
  const targets=spectatorTargets();
  if(targets.length<2) return;
  const index=targets.findIndex(p=>p.id===spectatorId);
  spectatorId=targets[(index+direction+targets.length)%targets.length].id;
  renderGame();
}
function scopeZoom(){return scoping?(scopeZooms[activeWeapon]??1):1;}
function input(){
  const canMove=canControl();
  return {
    forward:canMove?Number(controls.has("KeyW"))-Number(controls.has("KeyS")):0,
    strafe:canMove?Number(controls.has("KeyD"))-Number(controls.has("KeyA")):0,
    crouch:canMove&&(controls.has("KeyC")||controls.has("ShiftLeft")),
    sprint:canMove&&sprintToggled,
    weapon:canChooseWeapon()&&me.alive?activeWeapon:"",yaw:aim.yaw,pitch:aim.pitch,fire:canMove&&(holding||tap)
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
  frame.jump=canControl()&&jumpPressed;
  frame.throw=canControl()&&throwPressed;
  tap=jumpPressed=throwPressed=false;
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
    clearInput();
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
      if(shot.kind!=="impact"&&shot.weapon===activeWeapon) recoilAt=stateAt;
      if(shot.hit) hitAt=stateAt;
      if(shot.kind!=="impact"||shot.hit) playSound(shot.weapon,shot.hit);
    }
  }
  knives=new Map((state.knives??[]).map(knife=>[knife.id,{
    ...knife,previous:knives.get(knife.id)?.position??knife.position
  }]));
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
  else{
    selectArena(state.map);
    if(state.stage==="end"&&priorStage!=="end"){
      scoreboard=false;
      show("scoreboard",false);
      renderHighlights(state.highlights);
    }
    renderGame();
  }
}
function renderLobby(codes){
  show("invite",Boolean(me?.host&&codes.length));
  const newInviteKey=JSON.stringify(codes);
  if(newInviteKey!==inviteKey){
    inviteKey=newInviteKey;
    $("invite-code").replaceChildren(...codes.map(item=>new Option(item.code+" · "+item.adapter,item.code)));
    for(const [i,option] of [...$("invite-code").options].entries()){
      option.dataset.ip=codes[i].ip;
      option.dataset.link=codes[i].link??"";
    }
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
  $("map").value=s.map;
  selectArena(s.map);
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
  const rule=s.mode==="teams"
    ?"Team score adds each teammate’s bounty above 1. Friendly fire is off."
    :"Eliminations add the other player’s bounty to yours. Your bounty resets to 1 when you’re eliminated.";
  text("rule-help",rule+(minutes?" Tied rounds go to sudden death.":""));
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
  text("invite-address",selected?.dataset.ip??"");
  $("invite-link").value=selected?.dataset.link??"";
  $("copy-link").disabled=!$("invite-link").value;
}
$("invite-code").addEventListener("change",showAddress);
$("copy").addEventListener("click",async()=>{
  try{await navigator.clipboard.writeText($("invite-code").value);text("copy","Copied");}
  catch{text("copy","Select code");$("invite-code").focus();}
  setTimeout(()=>text("copy","Copy code"),1500);
});
$("copy-link").addEventListener("click",async()=>{
  const link=$("invite-link");
  try{await navigator.clipboard.writeText(link.value);text("copy-link","Copied");}
  catch{link.focus();link.select();text("copy-link","Link selected");}
  setTimeout(()=>text("copy-link","Copy link"),1500);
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
function renderHighlights(highlights){
  const awards=[];
  for(const [key,label] of [["steal","Biggest bounty steal"],["streak","Longest streak"],["comeback","Biggest comeback"]]){
    const award=highlights?.[key];
    if(!award?.value) continue;
    const row=make("div","");
    const detail=key==="comeback"?"closed a gap of "+award.value:
      award.value+(key==="steal"?" bounty":award.value===1?" elimination":" eliminations");
    row.append(make("dt",label),make("dd",award.player+" · "+detail));
    awards.push(row);
  }
  $("highlight-list").replaceChildren(...awards);
  show("highlight-list",awards.length>0);
  show("no-highlights",!awards.length);
}
function renderGame(){
  const end=state.stage==="end", canPlay=Boolean(me?.active);
  const alive=!end&&canPlay&&me.alive;
  const spectating=canSpectate();
  const locked=document.pointerLockElement===canvas;
  show("hud",alive&&locked);
  show("pause",alive&&!locked);
  show("deploy",!alive);
  show("deploy-heading",!spectating);
  show("spectating",spectating);
  $("deploy").classList.toggle("spectator-dock",spectating);
  $("deploy").classList.toggle("round-results",end);
  show("loadout",!alive&&!end&&canPlay);
  show("deploy-button",!alive&&!end&&canPlay);
  show("next-round",end&&Boolean(me?.host));
  show("highlights",end);
  text("game-map",arena.name);
  text("deploy-map",arena.name);
  text("game-mode",state.settings.mode==="teams"?"TEAMS":"FREE-FOR-ALL");
  text("team-score",state.settings.mode==="teams"?"AMBER "+state.scores[0]+" · "+state.scores[1]+" TEAL":"");
  if(spectating){
    const targets=spectatorTargets();
    const target=targets.find(p=>p.id===spectatorId)??targets.find(p=>p.id===me.killedBy)??targets[0];
    spectatorId=target?.id??null;
    text("spectator-target",target?target.name:"Waiting for players to deploy");
    $("spectator-target").dataset.team=target?.team??0;
    show("spectator-controls",targets.length>1);
    const killer=state.players.find(p=>p.id===me.killedBy);
    text("spectator-description",canPlay?(killer?"Eliminated by "+killer.name+".":"Choose a weapon to redeploy."):"You can deploy in the next round.");
  }else spectatorId=null;
  if(end){
    text("deploy-title",state.winner);
    const summary=me?.active?"Your bounty "+me.bounty+" · "+me.kills+" eliminations · "+me.deaths+" deaths":"The round has ended.";
    text("deploy-description",(state.suddenDeath?"Sudden death · ":"")+summary);
  }else if(alive){
    text("health",me.hp);
    text("own-bounty",me.bounty);
    text("bounty-label",me.bounty===state.mostWanted?"MOST WANTED":"BOUNTY");
    const equipping=activeWeapon!==me.weapon;
    const knife=activeWeapon==="knife";
    text("ammo",equipping||me.reloadAt?"…":knife?"60 / 30":me.ammo);
    text("hud-weapon",!equipping&&me.reloadAt?"RECHARGING":names[activeWeapon].toUpperCase());
    for(const item of $("weapon-keys").querySelectorAll("[data-weapon]")) {
      item.classList.toggle("equipped",item.dataset.weapon===activeWeapon);
    }
    for(const button of $("pause-weapons").querySelectorAll("button")) {
      const pressed=String(button.dataset.weapon===activeWeapon);
      if(button.getAttribute("aria-pressed")!==pressed) button.setAttribute("aria-pressed",pressed);
    }
    if(connectionLost) text("pointer-status","Host unavailable. Reconnecting…");
    else if($("pointer-status").textContent.startsWith("Host unavailable")) text("pointer-status","");
  }else if(!spectating){
    text("deploy-title","Choose your weapon");
    text("deploy-description","You are invincible for 5 seconds and can attack after 3 seconds.");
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
function tickHud(now,zoom){
  const ends=state.ends;
  if(state.stage==="end") text("clock","ROUND OVER");
  else if(state.suddenDeath) text("clock","SUDDEN DEATH");
  else if(state.settings.goal==="time"){
    const seconds=remaining(ends);
    text("clock",Math.floor(seconds/60)+":"+String(seconds%60).padStart(2,"0"));
  }else text("clock","FIRST TO "+state.settings.target);
  if(me?.alive&&state.stage==="play"){
    const shield=remaining(me.spawned+5000),lockout=remaining(me.spawned+3000);
    text("protection",shield?"SHIELD "+shield+"s"+(lockout?"  ·  SHOOTING IN "+lockout+"s":""):"");
    const crosshair=$("crosshair");
    const spread=me.weapon==="pulse"?me.spread??0:0;
    const spreadPixels=canvas.clientHeight/2*zoom*Math.tan(spread/2)/Math.tan(firstPersonFov/2);
    crosshair.style.setProperty("--crosshair-gap",Math.max(3,spreadPixels)+"px");
    crosshair.classList.toggle("confirm",now-hitAt<155);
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
function selectLoadout(weapon){
  selected=weapon;
  for(const item of $("loadout").querySelectorAll("button")) {
    item.setAttribute("aria-pressed",String(item.dataset.weapon===weapon));
  }
}
function chooseWeapon(weapon){
  if(!canChooseWeapon()) return;
  if(!me.alive){
    selectLoadout(weapon);
  }else if(activeWeapon!==weapon){
    activeWeapon=weapon;
    holding=tap=scoping=throwPressed=false;
    recoilAt=-1000;
    renderGame();
    schedule(0);
  }
}
for(const id of ["loadout","pause-weapons"]){
  $(id).addEventListener("click",event=>{
    const button=event.target.closest("button[data-weapon]");
    if(button) chooseWeapon(button.dataset.weapon);
  });
}
$("deploy-button").addEventListener("click",()=>{
  if(!me?.active||me.alive||pendingDeploy||remaining(me.deployAt)) return;
  pendingDeploy=true;
  requestMouse();
  send({type:"deploy",weapon:selected});
});
$("resume").addEventListener("click",requestMouse);
$("next-round").addEventListener("click",()=>send({type:"lobby"}));
$("spectate-prev").addEventListener("click",()=>cycleSpectator(-1));
$("spectate-next").addEventListener("click",()=>cycleSpectator(1));
document.addEventListener("pointerlockchange",()=>{
  if(document.pointerLockElement!==canvas) clearInput();
  if(state?.stage==="play") renderGame();
});
document.addEventListener("pointerlockerror",()=>{
  text("pointer-status","Mouse capture was blocked. Try the game in a full browser tab.");
});
document.addEventListener("mousemove",event=>{
  if(!canControl()) return;
  const zoom=scopeZoom();
  const sensitivity=zoom>1?.0025*.75/zoom:.0025;
  aim.yaw=(aim.yaw+event.movementX*sensitivity)%(Math.PI*2);
  aim.pitch=Math.max(-1.46,Math.min(1.46,aim.pitch-event.movementY*sensitivity));
});
document.addEventListener("mousedown",event=>{
  if(!canControl()) return;
  if(event.button===0) holding=tap=true;
  if(event.button===2){
    if(activeWeapon==="knife"){
      throwPressed=true;
      schedule(0);
    }else if(scopeZooms[activeWeapon]){
      scoping=true;
    }
  }
});
document.addEventListener("mouseup",event=>{
  if(event.button===0) holding=false;
  if(event.button===2) scoping=false;
});
document.addEventListener("contextmenu",event=>{
  if(document.pointerLockElement===canvas) event.preventDefault();
});
document.addEventListener("keydown",event=>{
  if(!session||state?.stage==="lobby") return;
  if(canSpectate()&&(event.code==="ArrowLeft"||event.code==="ArrowRight")){
    event.preventDefault();
    if(!event.repeat) cycleSpectator(event.code==="ArrowLeft"?-1:1);
    return;
  }
  if(event.code==="Tab"&&(document.pointerLockElement===canvas||state.stage==="end")){
    event.preventDefault();
    if(!scoreboard){
      scoreboard=true;
      holding=tap=scoping=jumpPressed=throwPressed=false;
      renderScores();
      show("scoreboard",true);
    }
    return;
  }
  const key=event.key?.toLowerCase();
  const weapon=weaponKeys.get(key)??weaponCodes.get(event.code)??
    ((!key||key==="unidentified")&&event.code==="KeyQ"?"knife":undefined);
  if(weapon&&canChooseWeapon()&&!event.ctrlKey&&!event.altKey&&!event.metaKey&&!event.isComposing){
    event.preventDefault();
    if(!event.repeat) chooseWeapon(weapon);
    return;
  }
  if(!canControl()) return;
  if(event.code==="KeyR"&&!event.repeat&&activeWeapon!=="knife"){send({type:"reload"});return;}
  if(event.code==="Space"){
    event.preventDefault();
    if(!event.repeat){jumpPressed=true;schedule(0);}
    return;
  }
  if(sprintKeys.has(event.code)){
    event.preventDefault();
    if(!event.repeat) sprintToggled=!sprintToggled;
  }else if(movementKeys.has(event.code)){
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
  const pitch={pulse:117,scatter:73,rail:183,knife:240}[weapon]??117;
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
function jumpHeight(player,now){
  if(!player.jumped) return 0;
  // Match the host's jump curve so the camera and avatars follow their hitboxes.
  const progress=(now-player.jumped)/550;
  return Math.max(0,4*.9*progress*(1-progress));
}
let lastFrame=0;
const reduceMotion=window.matchMedia("(prefers-reduced-motion: reduce)").matches;
function frame(now){
  const dt=Math.min(.05,(now-lastFrame)/1000);
  lastFrame=now;
  const controlling=state?.stage==="play"&&Boolean(me?.alive);
  const watched=state?.stage==="play"?avatars.get(spectatorId):null;
  const roundTime=state?matchNow():0;
  const zoom=controlling?scopeZoom():1;
  $("hud").classList.toggle("scoped",zoom>1);
  const angle=reduceMotion?0:Math.sin(now/16000)*.025;
  const camera={...arena.preview,x:arena.preview.x+angle*18,yaw:arena.preview.yaw+angle};
  if(controlling){
    const {forward,strafe,crouch,sprint}=input();
    const length=Math.hypot(forward,strafe);
    // Keep the prediction speed and eye height aligned with the LAN host.
    let speedScale=1;
    if(crouch) speedScale=.75;
    else if(sprint&&forward>0) speedScale=1.30;
    const speed=7*speedScale*dt/Math.max(1,length);
    const si=Math.sin(aim.yaw),co=Math.cos(aim.yaw);
    const x=position.x+(si*forward+co*strafe)*speed;
    const z=position.z+(-co*forward+si*strafe)*speed;
    if(clear(x,position.z)) position.x=x;
    if(clear(position.x,z)) position.z=z;
    moving+=(Math.min(1,length)-moving)*.15;
    step+=dt*13*speedScale;
    const eyeHeight=crouch?1.10:1.64;
    camera.x=position.x;camera.z=position.z;camera.y=eyeHeight+jumpHeight(me,roundTime);
    camera.yaw=aim.yaw;camera.pitch=aim.pitch;
  }
  for(const avatar of avatars.values()){
    avatar.y=jumpHeight(avatar.next??avatar,roundTime);
    if(!avatar.next) continue;
    const {x,z,yaw,pitch,alive,team,spawned,crouched,weapon,bounty}=avatar.next;
    const t=Math.min(1,dt*14);
    avatar.x+=(x-avatar.x)*t;avatar.z+=(z-avatar.z)*t;
    avatar.yaw+=Math.atan2(Math.sin(yaw-avatar.yaw),Math.cos(yaw-avatar.yaw))*t;
    avatar.pitch+=(pitch-avatar.pitch)*t;
    avatar.alive=alive;avatar.team=team;avatar.spawned=spawned;avatar.crouched=crouched;avatar.weapon=weapon;
    avatar.bounty=bounty;
  }
  if(watched){
    camera.x=watched.x;camera.z=watched.z;camera.y=watched.y+(watched.crouched?1.10:1.64);
    camera.yaw=watched.yaw;camera.pitch=watched.pitch;
  }
  const active=state&&state.stage!=="lobby"?state:null;
  const watchedShot=watched&&state.shots?.findLast(shot=>shot.by===watched.id&&shot.weapon===watched.weapon&&shot.kind!=="impact");
  const shotAge=watched?roundTime-(watchedShot?.at??-Infinity):now-recoilAt;
  if(active) tickHud(now,zoom);
  renderer.render(camera,{state:active,players:avatars,knives:knives.values(),firstPerson:controlling||Boolean(watched),
    subject:watched?.id??session?.id,weapon:watched?.weapon??activeWeapon,zoom,
    travel:controlling&&!reduceMotion?moving:0,step,recoil:Math.max(0,1-shotAge/190),now:roundTime});
  requestAnimationFrame(frame);
}
async function mapAsset(file){
  const asset=await fetch(new URL("./"+file+"?v=4",import.meta.url));
  if(!asset.ok) throw new Error("Could not load the arenas.");
  return asset.json();
}
try{
  const maps=await mapAsset("maps.json");
  const worlds=await Promise.all(maps.map(({file})=>mapAsset(file)));
  for(const [i,{id}] of maps.entries()) arenas.set(id,worlds[i]);
  $("map").replaceChildren(new Option("Random each round","random"),...Array.from(arenas,([id,world])=>new Option(world.name,id)));
  arena=arenas.values().next().value;
  renderer=makeRenderer(canvas,arena,$("nametags"));
  requestAnimationFrame(frame);
}catch(error){
  console.error(error);
  text("entry-error",error.message);
}
