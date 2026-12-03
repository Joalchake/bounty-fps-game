import {firstPersonFov,makeRenderer} from "./scene.js?v=6";

const $ = (id) => document.getElementById(id);
const show=(id,on)=>$(id).classList.toggle("hidden",!on);
const text=(id,value)=>{if($(id).textContent!==String(value)) $(id).textContent=value;};
const version=7;
const path="/_yard/";
const names={pulse:"Pulse",scatter:"Scatter",rail:"Rail",knife:"Knife",heal:"Medkit"};
const raidItems=["pulse","scatter","rail","heal"];
const modes={ffa:"Free-for-all",teams:"Teams",duel:"Duel",extraction:"Extraction"};
const weaponKeys=new Map([["1","pulse"],["2","scatter"],["3","rail"],["q","knife"]]);
const weaponCodes=new Map([
  ["Digit1","pulse"],["Digit2","scatter"],["Digit3","rail"],
  ["Numpad1","pulse"],["Numpad2","scatter"],["Numpad3","rail"]
]);
const scopeZooms={pulse:1.5,rail:2.5};
const movementKeys=new Set(["KeyW","KeyA","KeyS","KeyD"]);
const crouchKeys=new Set(["KeyC","ShiftLeft"]);
const sprintKeys=new Set(["ControlLeft","ControlRight","KeyX"]);
const jumpDuration=550, slideDuration=550;
const crouchSpeed=.75, sprintSpeed=1.30, slideBoost=.20;
const teams=["Unassigned","Amber","Teal"];
const controls=new Set();
const arenas=new Map();
const actions=[];
let session=null, state=null, me=null, stateAt=0;
let lastShot=0, recoilAt=-1000, hitAt=-1000, damageAt=-1000;
let renderer, arena, timer, scoreboard=false, holding=false, tap=false;
let scoping=false, sprintToggled=false, jumpPressed=false, throwPressed=false;
let slidePressed=false, slideInFlight=false;
let selected="pulse", activeWeapon="pulse", moving=0, step=0;
let targetConfig, settingsPending=0, listKey="", feedKey="";
let normalMap="random", packDraft=null, pendingPacks=0;
let pendingDeploy=false, connectionLost=false, misses=0;
let raidNoticeUntil=0, raidMapKey="";
let lobbyError="";
let spectatorId=null;
let audioContext;
const aim={yaw:0,pitch:0};
const position={x:0,z:0};
const avatars=new Map();
let knives=new Map();
const canvas=$("view");
$("name").value=getStorage("yard-name");
const query=new URLSearchParams(location.search);
const prefilled=query.get("c")||query.get("join");
const peerMode=document.documentElement.hasAttribute("data-browser-hosted")&&query.get("mode")!=="server";
const lanModule=peerMode?await import("./lan.js?v=8"):null;
const lan=lanModule?.createLANTransport();
const profileKey=peerMode?"yard-lan-profile":"yard-profile";
show("lan-host-fields",peerMode);
if(peerMode){
  text("connection","Browser multiplayer");
  $("code").pattern="[0-9]{8}";
  $("code").inputMode="numeric";
  $("code").placeholder="8 digits";
  $("lan-ip").value=getStorage("yard-lan-ip",true);
}
if(prefilled) $("code").value=cleanCode(prefilled);

function getStorage(key,persistent=false){try{return (persistent?localStorage:sessionStorage).getItem(key)||"";}catch{return "";}}
function setStorage(key,value,persistent=false){
  try{
    const storage=persistent?localStorage:sessionStorage;
    if(value) storage.setItem(key,value);
    else storage.removeItem(key);
  }catch{/* Storage is optional. */}
}
function cleanCode(value){return value.replace(peerMode?/[^0-9]/g:/[^2-9A-HJ-NP-Z]/gi,"").slice(0,8).toUpperCase();}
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

async function post(route,body){
  if(lan) return lan.post(route,body);
  const response=await fetch(path+route,{method:"POST",headers:{"Content-Type":"application/json"},
    body:JSON.stringify(body),cache:"no-store",credentials:"same-origin",signal:AbortSignal.timeout(route==="poll"?4000:75000)});
  const json=await response.json().catch(()=>null);
  if(!response.ok||!json){
    const error=new Error(json?.error||"The game server may still be starting. Try again in a moment.");
    error.status=response.ok?503:response.status;
    throw error;
  }
  return json;
}

function connectButtons(disabled){
  $("host").disabled=disabled;
  $("join").disabled=disabled;
}
function enterLobby(next,result){
  session=next;
  if(!peerMode) setStorage("yard-seat",JSON.stringify(next));
  if(result.profile) setStorage(profileKey,result.profile,true);
  text("connection","Connected");
  show("leave",true);
  misses=0;
  applyState(result);
  schedule(0);
}
async function connect(route){
  if($("join").disabled) return;
  const name=$("name").value.trim();
  text("entry-error","");
  if(!name){
    $("name").focus();
    text("entry-error","Enter a player name.");
    return;
  }
  connectButtons(true);
  const code=$("code").value;
  try {
    if(!renderer) throw new Error("The arena is still loading or WebGL is unavailable.");
    const ip=peerMode&&route==="create"?$("lan-ip").value.trim():undefined;
    if(ip!==undefined&&!lanModule.lanCode(ip)){
      $("lan-ip").focus();
      throw new Error("Enter the IPv4 address of your Wi-Fi or Ethernet adapter.");
    }
    let profile=getStorage(profileKey,true);
    if(peerMode&&!profile){
      profile=Array.from(crypto.getRandomValues(new Uint8Array(24)),byte=>byte.toString(16).padStart(2,"0")).join("");
      setStorage(profileKey,profile,true);
    }
    const result=await post(route,{name,code:route==="join"?code:undefined,ip,version,profile});
    if(result.version!==version) throw new Error("Refresh the player page to load the latest version.");
    if(ip) setStorage("yard-lan-ip",ip,true);
    setStorage("yard-name",name);
    enterLobby({token:result.token,id:result.id,code:result.code},result);
  }catch(error){
    text("entry-error",error instanceof TypeError||error.name==="TimeoutError"
        ?peerMode?"Couldn’t reach the signaling relay or the LAN host. Try again.":"Couldn’t reach the game server. Try again."
        :error.message);
  }finally{
    connectButtons(false);
  }
}
async function restoreSeat(){
  if(peerMode) return;
  let seat;
  try{seat=JSON.parse(getStorage("yard-seat"));}catch{/* Discard unrecognized storage. */}
  if(!seat?.token||!seat.code||!seat.id||prefilled&&cleanCode(prefilled)!==seat.code) return;
  connectButtons(true);
  try{
    const result=await post("poll",{token:seat.token,code:seat.code});
    if(result.state) enterLobby(seat,result);
  }catch(error){
    if(error.status===401||error.status===404) setStorage("yard-seat","");
  }finally{
    connectButtons(false);
  }
}
$("join-form").addEventListener("submit",event=>{
  event.preventDefault();
  void connect("join");
});
$("host").addEventListener("click",()=>void connect("create"));
$("code").addEventListener("input",event=>{event.target.value=cleanCode(event.target.value);});
$("leave").addEventListener("click",()=>leave());
window.addEventListener("pagehide",()=>lan?.close());

function leave(problem=""){
  const quitting=session;
  session=null;
  setStorage("yard-seat","");
  clearTimeout(timer);
  if(quitting&&!problem) void post("poll",{token:quitting.token,code:quitting.code,action:{type:"leave"}}).catch(()=>{});
  lan?.close();
  if(document.pointerLockElement===canvas) document.exitPointerLock();
  state=me=targetConfig=null;
  actions.length=0;
  lastShot=0;
  spectatorId=null;
  avatars.clear();
  knives.clear();
  settingsPending=0;
  pendingPacks=0;
  packDraft=null;
  normalMap="random";
  raidNoticeUntil=0;
  lobbyError="";
  pendingDeploy=connectionLost=false;
  listKey=feedKey=raidMapKey="";
  clearInput();
  selectArena("switchyard");
  document.body.classList.remove("playing");
  show("entry",true);
  show("lobby",false);
  show("game",false);
  show("leave",false);
  show("invite",false);
  text("stash-status","");
  text("entry-error",problem);
  text("connection",peerMode?"Browser multiplayer":"Online multiplayer");
}

function clearInput(){
  controls.clear();
  holding=tap=scoping=sprintToggled=jumpPressed=throwPressed=slidePressed=slideInFlight=scoreboard=false;
  show("scoreboard",false);
}
function canChooseWeapon(){return state?.stage==="play"&&Boolean(me?.active);}
function canControl(){return canChooseWeapon()&&me.alive&&document.pointerLockElement===canvas&&!scoreboard;}
function extractionMode(){return state?.settings.mode==="extraction";}
function canDeploy(){return state?.stage==="play"&&me?.active&&!me.alive&&(!extractionMode()||state.extraction?.status==="ready");}
function canSpectate(){
  return state?.stage==="play"&&me&&!me.alive&&
    (!me.active||Boolean(me.killedBy)||extractionMode()&&state.extraction?.status==="extracted");
}
function hasWeapon(weapon){return !extractionMode()||weapon==="knife"||Boolean(state.extraction?.carried?.[weapon]);}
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
function holdingCrouch(){return controls.has("KeyC")||controls.has("ShiftLeft");}
function input(){
  const canMove=canControl();
  return {
    forward:canMove?Number(controls.has("KeyW"))-Number(controls.has("KeyS")):0,
    strafe:canMove?Number(controls.has("KeyD"))-Number(controls.has("KeyA")):0,
    crouch:canMove&&holdingCrouch(),
    sprint:canMove&&sprintToggled,
    weapon:canChooseWeapon()&&me.alive?activeWeapon:"",yaw:aim.yaw,pitch:aim.pitch,fire:canMove&&(holding||tap)
  };
}
function send(action){
  if(!session) return;
  if(["start","settings","team"].includes(action.type)) lobbyError="";
  actions.push(action);
  schedule(0);
}
let busy=false;
function schedule(delay){clearTimeout(timer);timer=setTimeout(poll,delay);}
async function poll(){
  const current=session;
  if(!current||busy) return;
  busy=true;
  const sentAt=performance.now();
  const command=actions.shift();
  const frame=input();
  frame.jump=canControl()&&jumpPressed;
  frame.throw=canControl()&&throwPressed;
  frame.slide=slideInFlight=canControl()&&slidePressed;
  tap=jumpPressed=throwPressed=slidePressed=false;
  try{
    const result=await post("poll",{token:current.token,code:current.code,life:me?.life||0,input:frame,action:command});
    if(current!==session) return;
    misses=0;
    connectionLost=false;
    text("connection","Connected");
    if(result.error&&["start","settings","team"].includes(command?.type)) lobbyError=result.error;
    applyState(result);
    if(["loadout","buy","sell"].includes(command?.type)) text("stash-status",result.error??"");
    if(command?.type==="deploy"){
      text("game-status",result.error??"");
      if(result.error&&document.pointerLockElement===canvas) document.exitPointerLock();
    }
    if(result.error&&["heal","interact"].includes(command?.type)) raidNotice(result.error);
  }catch(error){
    if(current!==session) return;
    if(error.status===401||error.status===404){leave(error.message);return;}
    misses++;
    if(misses>=2){
      connectionLost=true;
      clearInput();
      if(document.pointerLockElement===canvas) document.exitPointerLock();
      text("connection","Connection lost");
      text(state.stage==="lobby"?"lobby-status":"game-status","Reconnecting to the game server…");
    }
  }finally{
    busy=false;
    slideInFlight=false;
    if(current===session){
      if(command?.type==="settings") settingsPending=Math.max(0,settingsPending-1);
      if(command?.type==="deploy") pendingDeploy=false;
      if(command?.type==="loadout"){
        pendingPacks=Math.max(0,pendingPacks-1);
        if(!pendingPacks) packDraft=null;
        if(state.stage==="lobby") renderStash();
      }
      if(state.stage==="lobby"&&command?.type==="settings"&&!settingsPending){
        targetConfig={...state.settings};
        renderLobby();
      }
    }
    const playDelay=peerMode?30:Math.max(0,30-(performance.now()-sentAt));
    if(session) schedule(actions.length||slidePressed?0:misses?800:state.stage==="play"?playDelay:420);
  }
}

function applyState(result){
  const previous=me, priorStage=state?.stage, previousRaid=state?.extraction;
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
  if(extractionMode()&&previous?.alive&&me?.alive) showLootGained(previousRaid,state.extraction);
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
  if(state.stage==="lobby") renderLobby();
  else{
    selectArena(state.map);
    if(state.stage==="end"&&priorStage!=="end"){
      scoreboard=false;
      show("scoreboard",false);
      if(["ffa","teams"].includes(state.settings.mode)) renderHighlights(state.highlights);
    }
    renderGame();
  }
}
function renderLobby(){
  show("invite",Boolean(session.code));
  if($("invite-code").value!==session.code){
    $("invite-code").value=session.code;
    const invite=new URL(location.pathname,location.origin);
    invite.searchParams.set("c",session.code);
    $("invite-link").value=invite.href;
  }
  if(!settingsPending||!targetConfig) targetConfig={...state.settings};
  renderSettings();
  renderStash();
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
  const needsPlayers=targetConfig.mode==="duel"?state.players.length!==2:targetConfig.mode!=="extraction"&&state.players.length<2;
  const manual=targetConfig.mode==="teams"&&targetConfig.teams==="manual";
  const needsTeams=manual&&(!state.players.some(p=>p.team===1)||!state.players.some(p=>p.team===2)||state.players.some(p=>p.team===0));
  $("start").disabled=needsPlayers||needsTeams;
  const hint=needsPlayers?(targetConfig.mode==="duel"?"A duel requires exactly two players.":"Waiting for at least one more player."):me?.host
    ?needsTeams?"Assign every player and put at least one on each team.":""
    :"Waiting for the host to start.";
  text("lobby-status",lobbyError||hint);
}
function renderSettings(){
  const s=targetConfig;
  const duel=s.mode==="duel", extraction=s.mode==="extraction";
  $("mode").value=s.mode;
  $("mode").querySelector('[value="duel"]').disabled=state.players.length!==2;
  $("teams").value=s.teams;
  $("map").value=s.map;
  if(!extraction) normalMap=s.map;
  selectArena(s.map);
  $("goal").value=s.goal;
  show("map-field",!extraction);
  show("extraction-map",extraction);
  show("teams-field",s.mode==="teams");
  show("round-limit",!duel);
  show("goal-field",!extraction);
  const minutes=s.goal==="time"||extraction;
  if($("limit").dataset.unit!==s.goal){
    $("limit").dataset.unit=s.goal;
    const low=minutes?3:5,high=minutes?15:30;
    $("limit").replaceChildren(...Array.from({length:high-low+1},(_,i)=>new Option(String(i+low),String(i+low))));
  }
  $("limit").value=String(minutes?s.minutes:s.target);
  text("limit-label",minutes?"MINUTES":"BOUNTY");
  for(const select of $("settings").querySelectorAll("select")) select.disabled=!me?.host;
  const rule={duel:"Two players. First to five eliminations wins.",
    extraction:"Loot chests and fallen players. Reach an exit before the raid ends to move your haul into your stash.",
    teams:"Team score adds each teammate’s bounty above 1. Friendly fire is off.",
    ffa:"Eliminations add the other player’s bounty to yours. Your bounty resets to 1 when you’re eliminated."}[s.mode];
  text("rule-help",rule+(minutes&&!extraction&&!duel?" Tied rounds go to sudden death.":""));
}
$("settings").addEventListener("change",event=>{
  if(!targetConfig||!me?.host) return;
  const {id,value}=event.target;
  const key=id==="limit"?targetConfig.goal==="bounty"?"target":"minutes":id;
  targetConfig={...targetConfig,[key]:id==="limit"?Number(value):value};
  if(id==="mode"){
    if(value==="extraction") Object.assign(targetConfig,{goal:"extract",map:"frontier"});
    else {
      targetConfig.map=normalMap;
      if(value==="duel") targetConfig.goal="kills";
      else if(!["time","bounty"].includes(targetConfig.goal)) targetConfig.goal="time";
    }
  }
  settingsPending++;
  renderSettings();
  renderStash();
  send({type:"settings",settings:targetConfig});
});
$("settings").addEventListener("submit",event=>event.preventDefault());
$("start").addEventListener("click",()=>send({type:"start"}));
$("copy").addEventListener("click",async()=>{
  const code=$("invite-code");
  try{await navigator.clipboard.writeText(code.value);text("copy","Copied");}
  catch{code.focus();code.select();text("copy","Code selected");}
  setTimeout(()=>text("copy","Copy code"),1500);
});
$("copy-link").addEventListener("click",async()=>{
  const link=$("invite-link");
  try{await navigator.clipboard.writeText(link.value);text("copy-link","Copied");}
  catch{link.focus();link.select();text("copy-link","Link selected");}
  setTimeout(()=>text("copy-link","Copy link"),1500);
});
const stashRows=new Map(raidItems.map(item=>{
  const row=make("tr","");
  const name=make("th",names[item]);
  name.scope="row";
  const quantity=make("td","0");
  const packCell=make("td","");
  const pack=make("select","");
  pack.setAttribute("aria-label","Pack "+names[item]);
  pack.addEventListener("change",()=>{
    packDraft={...(packDraft??state.extraction.loadout),[item]:Number(pack.value)};
    pendingPacks++;
    send({type:"loadout",items:packDraft});
  });
  packCell.append(pack);
  const market=make("td","");
  const trade=make("div","","market-actions");
  const buy=make("button","Buy","quiet"),sell=make("button","Sell","quiet");
  for(const [type,button] of [["buy",buy],["sell",sell]]){
    button.type="button";
    button.addEventListener("click",()=>send({type,item}));
    trade.append(button);
  }
  market.append(trade);
  row.append(name,quantity,packCell,market);
  $("stash-rows").append(row);
  return [item,{quantity,pack,buy,sell}];
}));
function renderStash(){
  const inventory=state.extraction;
  const visible=targetConfig?.mode==="extraction"&&Boolean(inventory);
  show("stash",visible);
  if(!visible) return;
  text("stash-coins",inventory.coins+" coins");
  for(const [item,{quantity,pack,buy,sell}] of stashRows){
    const stored=inventory.stash[item]??0;
    if(quantity.textContent!==String(stored)) quantity.textContent=stored;
    const capacity=Math.min(stored,item==="heal"?5:1);
    if(pack.options.length!==capacity+1){
      pack.replaceChildren(...Array.from({length:capacity+1},(_,n)=>new Option(String(n),String(n))));
    }
    pack.disabled=capacity===0;
    pack.value=String(Math.min(capacity,(packDraft??inventory.loadout)[item]??0));
    const price=inventory.market.find(entry=>entry.item===item);
    for(const [type,button] of [["buy",buy],["sell",sell]]){
      button.disabled=!price||(type==="buy"?inventory.coins<price.buy:stored===0);
      const label=type==="buy"?"Buy":"Sell";
      const value=price?label+" "+price[type]:label;
      if(button.textContent!==value){
        button.textContent=value;
        button.setAttribute("aria-label",label+" "+names[item]+(price?" for "+price[type]+" coins":""));
      }
    }
  }
}
function renderScores(){
  if(!state||!session) return;
  const bounty=["ffa","teams"].includes(state.settings.mode);
  show("score-bounty",bounty);
  const players=[...state.players].sort((a,b)=>(bounty?b.bounty-a.bounty:0)||b.kills-a.kills||a.name.localeCompare(b.name));
  const rows=players.map(p=>{
    const tr=make("tr","");
    const label=make("td",p.name+(p.id===session.id?" · you":""),p.team===1?"team-red":p.team===2?"team-blue":"");
    tr.append(label);
    if(bounty) tr.append(make("td",p.active?p.bounty:"—"));
    tr.append(make("td",p.active?p.kills:"—"),make("td",p.active?p.deaths:"—"));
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
function formatItems(items){
  return raidItems.filter(item=>items?.[item]>0).map(item=>{
    const count=items[item];
    return count===1?names[item]:`${count} × ${names[item]}`;
  });
}
function raidNotice(message){
  raidNoticeUntil=performance.now()+3500;
  text("raid-notice",message);
  show("raid-notice",true);
}
function showLootGained(previous,next){
  if(!previous||!next) return;
  const loot=Object.fromEntries(raidItems.map(item=>[item,(next.carried[item]??0)-(previous.carried[item]??0)]));
  const found=formatItems(loot);
  const coins=next.raidCoins-previous.raidCoins;
  if(coins>0) found.push(coins+" coins");
  if(found.length) raidNotice("Picked up "+found.join(" · "));
}
function nearestRaidAction(){
  if(!me?.alive) return null;
  const distance=point=>Math.hypot(me.x-point.x,me.z-point.z);
  const exit=(state.exits??[]).find(point=>distance(point)<=point.radius);
  if(exit) return {id:exit.id,label:"Extract at "+exit.label};
  const loot=(state.loot??[]).filter(point=>distance(point)<=2.5).sort((a,b)=>distance(a)-distance(b))[0];
  return loot?{id:loot.id,label:loot.kind==="body"?"Loot body":"Open chest"}:null;
}
function renderGame(){
  const end=state.stage==="end", canPlay=Boolean(me?.active);
  const alive=!end&&canPlay&&me.alive;
  const spectating=canSpectate();
  const mode=state.settings.mode, raid=extractionMode(), duel=mode==="duel";
  const inventory=state.extraction;
  const deployable=canDeploy();
  const status=inventory?.status;
  const locked=document.pointerLockElement===canvas;
  show("hud",alive&&locked);
  show("pause",alive&&!locked);
  show("deploy",!alive);
  show("deploy-heading",!spectating);
  show("spectating",spectating);
  show("raid-map-panel",raid&&alive&&locked);
  show("heal-key",raid);
  show("interact-key",raid);
  $("deploy").classList.toggle("spectator-dock",spectating);
  $("deploy").classList.toggle("round-results",end);
  show("loadout",deployable&&!raid);
  show("raid-pack",deployable&&raid);
  if(deployable&&raid) text("raid-pack-items",[...formatItems(inventory.loadout),"Knife"].join(" · "));
  show("deploy-button",deployable);
  show("next-round",end&&Boolean(me?.host));
  show("highlights",end&&!raid&&!duel);
  text("game-map",arena.name);
  text("deploy-map",arena.name);
  text("game-mode",modes[mode].toUpperCase());
  const duelScore=duel?(state.players.filter(p=>p.active).map(p=>p.name+" "+p.kills)).join(" · "):"";
  text("team-score",mode==="teams"?"AMBER "+state.scores[0]+" · "+state.scores[1]+" TEAL":duelScore);
  if(spectating){
    const targets=spectatorTargets();
    const target=targets.find(p=>p.id===spectatorId)??targets.find(p=>p.id===me.killedBy)??targets[0];
    spectatorId=target?.id??null;
    text("spectator-target",target?target.name:"Waiting for players to deploy");
    $("spectator-target").dataset.team=target?.team??0;
    show("spectator-controls",targets.length>1);
    const killer=state.players.find(p=>p.id===me.killedBy);
    const outcome=status==="extracted"?"Extracted. Your haul is in your stash.":
      status==="dead"?"You lost the gear you carried.":"";
    text("spectator-description",canPlay?(killer?["Eliminated by "+killer.name+".",outcome].filter(Boolean).join(" "):outcome||"Choose a weapon to redeploy."):
      "You can deploy in the next round.");
  }else spectatorId=null;
  if(end){
    text("deploy-title",state.winner);
    const combatSummary=me?.active?me.kills+" eliminations · "+me.deaths+" deaths":"The round has ended.";
    const summary=raid?(status==="extracted"?"Extracted. Your haul is in your stash.":status==="dead"?"You lost the gear you carried.":"The raid has ended."):
      !duel&&me?.active?"Your bounty "+me.bounty+" · "+combatSummary:combatSummary;
    text("deploy-description",(state.suddenDeath?"Sudden death · ":"")+summary);
  }else if(alive){
    text("health",me.hp);
    text("own-bounty",raid?inventory?.raidCoins??0:duel?me.kills+" / 5":me.bounty);
    text("bounty-label",raid?"LOOT COINS":duel?"ELIMS":me.bounty===state.mostWanted?"MOST WANTED":"BOUNTY");
    if(raid) text("raid-heals",(inventory?.carried.heal??0)+" medkit"+(inventory?.carried.heal===1?"":"s"));
    const equipping=activeWeapon!==me.weapon;
    const knife=activeWeapon==="knife";
    text("ammo",equipping||me.reloadAt?"…":knife?"60 / 30":me.ammo);
    text("hud-weapon",!equipping&&me.reloadAt?"RECHARGING":names[activeWeapon].toUpperCase());
    for(const item of $("weapon-keys").querySelectorAll("[data-weapon]")) {
      item.classList.toggle("equipped",item.dataset.weapon===activeWeapon);
      item.classList.toggle("hidden",!hasWeapon(item.dataset.weapon));
    }
    for(const button of $("pause-weapons").querySelectorAll("button")) {
      button.disabled=!hasWeapon(button.dataset.weapon);
      const pressed=String(button.dataset.weapon===activeWeapon);
      if(button.getAttribute("aria-pressed")!==pressed) button.setAttribute("aria-pressed",pressed);
    }
    if(connectionLost) text("pointer-status","Reconnecting to the game server…");
    else if($("pointer-status").textContent.startsWith("Reconnecting")) text("pointer-status","");
  }else if(!spectating){
    text("deploy-title",raid?"Ready to raid":"Choose your weapon");
    text("deploy-description",raid?"Open chests and loot bodies. Reach a marked exit to stash what you carry.":
      "You are invincible for 5 seconds and can attack after 3 seconds.");
  }
  const currentFeed=JSON.stringify([mode,state.feed]);
  if(currentFeed!==feedKey){
    feedKey=currentFeed;
    $("kill-feed").replaceChildren(...(state.feed??[]).slice(-4).reverse().map(event=>{
      const row=make("div",event.by+" → "+event.victim);
      if(!duel&&!raid) row.append(" ",make("b","+"+event.amount));
      return row;
    }));
  }
  if(scoreboard) renderScores();
}
function tickHud(now,zoom){
  const ends=state.ends;
  if(state.stage==="end") text("clock","ROUND OVER");
  else if(state.suddenDeath) text("clock","SUDDEN DEATH");
  else if(state.settings.goal==="time"||extractionMode()){
    const seconds=remaining(ends);
    text("clock",Math.floor(seconds/60)+":"+String(seconds%60).padStart(2,"0"));
  }else text("clock",state.settings.mode==="duel"?"FIRST TO 5":"FIRST TO "+state.settings.target);
  if(me?.alive&&state.stage==="play"){
    const shield=remaining(me.spawned+5000),lockout=remaining(me.spawned+3000);
    text("protection",shield?"SHIELD "+shield+"s"+(lockout?"  ·  SHOOTING IN "+lockout+"s":""):"");
    const crosshair=$("crosshair");
    const spread=me.weapon==="pulse"?me.spread??0:0;
    const spreadPixels=canvas.clientHeight/2*zoom*Math.tan(spread/2)/Math.tan(firstPersonFov/2);
    crosshair.style.setProperty("--crosshair-gap",Math.max(3,spreadPixels)+"px");
    crosshair.classList.toggle("confirm",now-hitAt<155);
    $("damage").style.opacity=String(Math.max(0,1-(now-damageAt)/380)*.7);
    if(extractionMode()){
      const target=nearestRaidAction();
      show("raid-prompt",Boolean(target));
      if(target) text("raid-prompt","[E] "+target.label);
      show("raid-notice",now<raidNoticeUntil);
      if(document.pointerLockElement===canvas) drawRaidMap();
    }else{
      show("raid-prompt",false);
      show("raid-notice",false);
    }
  }else if(canDeploy()){
    const seconds=remaining(me.deployAt);
    text("deploy-button",seconds?"Deploy in "+seconds+"s":"Deploy");
    $("deploy-button").disabled=seconds>0||pendingDeploy||connectionLost;
  }
}
const raidMap=$("raid-map");
const mapCtx=raidMap.getContext("2d");
function drawRaidMap(){
  if(!mapCtx) return;
  const loot=state.loot??[], exits=state.exits??[];
  const key=JSON.stringify([state.map,position.x.toFixed(1),position.z.toFixed(1),aim.yaw.toFixed(2),loot,exits]);
  if(key===raidMapKey) return;
  raidMapKey=key;
  const {width,height}=raidMap;
  const scale=Math.min((width-20)/(arena.bounds.x*2),(height-24)/(arena.bounds.z*2));
  const x=value=>width/2+value*scale, z=value=>height/2+value*scale;
  const dot=(px,pz,size)=>{
    mapCtx.beginPath();
    mapCtx.arc(px,pz,size,0,Math.PI*2);
  };
  mapCtx.fillStyle="#141914";
  mapCtx.fillRect(0,0,width,height);
  mapCtx.fillStyle="#282f28";
  const {x:zoneX,z:zoneZ}=state.zone;
  mapCtx.fillRect(x(-zoneX),z(-zoneZ),zoneX*scale*2,zoneZ*scale*2);
  mapCtx.fillStyle="#5b6258";
  for(const block of arena.boxes){
    if(block.solid) mapCtx.fillRect(x(block.x-block.w/2),z(block.z-block.d/2),block.w*scale,block.d*scale);
  }
  mapCtx.lineWidth=2;
  mapCtx.strokeStyle="#89d1a7";
  for(const exit of exits){
    dot(x(exit.x),z(exit.z),Math.max(4,exit.radius*scale));
    mapCtx.stroke();
  }
  for(const point of loot){
    mapCtx.fillStyle=point.kind==="body"?"#f09282":"#f6c780";
    mapCtx.save();
    mapCtx.translate(x(point.x),z(point.z));
    if(point.kind==="body") mapCtx.rotate(Math.PI/4);
    mapCtx.fillRect(-2,-2,4,4);
    mapCtx.restore();
  }
  mapCtx.fillStyle="#f5f2d8";
  mapCtx.font="700 11px monospace";
  mapCtx.fillText("N",width/2-3,11);
  mapCtx.save();
  mapCtx.translate(x(position.x),z(position.z));
  mapCtx.rotate(aim.yaw);
  mapCtx.beginPath();
  mapCtx.moveTo(0,-7);
  mapCtx.lineTo(5,5);
  mapCtx.lineTo(0,2);
  mapCtx.lineTo(-5,5);
  mapCtx.closePath();
  mapCtx.strokeStyle="#171b17";
  mapCtx.stroke();
  mapCtx.fill();
  mapCtx.restore();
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
    if(!extractionMode()) selectLoadout(weapon);
  }else if(hasWeapon(weapon)&&activeWeapon!==weapon){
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
  if(!canDeploy()||pendingDeploy||remaining(me.deployAt)) return;
  pendingDeploy=true;
  requestMouse();
  send({type:"deploy",weapon:extractionMode()?undefined:selected});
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
      holding=tap=scoping=jumpPressed=throwPressed=slidePressed=false;
      renderScores();
      show("scoreboard",true);
    }
    return;
  }
  const key=event.key?.toLowerCase();
  const weapon=weaponKeys.get(key)??weaponCodes.get(event.code)??
    ((!key||key==="unidentified")&&event.code==="KeyQ"?"knife":undefined);
  if(weapon&&canChooseWeapon()&&(me.alive||!extractionMode())&&!event.ctrlKey&&!event.altKey&&!event.metaKey&&!event.isComposing){
    event.preventDefault();
    if(!event.repeat) chooseWeapon(weapon);
    return;
  }
  if(!canControl()) return;
  if(extractionMode()&&!event.repeat){
    if(event.code==="KeyE"){
      const target=nearestRaidAction();
      if(target) send({type:"interact",target:target.id});
      return;
    }
    if(event.code==="KeyH"){
      send({type:"heal"});
      return;
    }
  }
  if(event.code==="KeyR"&&!event.repeat&&activeWeapon!=="knife"){send({type:"reload"});return;}
  if(event.code==="Space"){
    event.preventDefault();
    if(!event.repeat){jumpPressed=true;schedule(0);}
    return;
  }
  if(sprintKeys.has(event.code)){
    event.preventDefault();
    if(!event.repeat) sprintToggled=!sprintToggled;
  }else if(crouchKeys.has(event.code)){
    if(!event.repeat&&!holdingCrouch()&&sprintToggled&&controls.has("KeyW")&&!controls.has("KeyS")){
      slidePressed=true;
      schedule(0);
    }
    controls.add(event.code);
    event.preventDefault();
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
  const progress=(now-player.jumped)/jumpDuration;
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
    const normalization=Math.max(1,length);
    const slide=me.slide;
    const elapsed=slide?roundTime-slide.start:Infinity;
    const sliding=elapsed>=0&&elapsed<slideDuration;
    const jumpAge=roundTime-(me.jumped??0);
    const waitingForLanding=elapsed<0||(slidePressed||slideInFlight)&&jumpAge>jumpDuration/2&&jumpAge<jumpDuration;
    const crouched=sliding||crouch&&!waitingForLanding;
    // Keep the prediction speed and eye height aligned with the server.
    let speedScale=1;
    if(sliding){
      const startSpeed=sprintSpeed+(slide.boosted?slideBoost:0);
      speedScale=startSpeed+(crouchSpeed-startSpeed)*elapsed/slideDuration;
    }else if(crouched) speedScale=crouchSpeed;
    else if(sprint&&forward>0) speedScale=sprintSpeed;
    const speed=7*speedScale*dt;
    const si=Math.sin(aim.yaw),co=Math.cos(aim.yaw);
    const dx=sliding?slide.x:(si*forward+co*strafe)/normalization;
    const dz=sliding?slide.z:(-co*forward+si*strafe)/normalization;
    const x=position.x+dx*speed;
    const z=position.z+dz*speed;
    if(clear(x,position.z)) position.x=x;
    if(clear(position.x,z)) position.z=z;
    moving+=((sliding?0:Math.min(1,length))-moving)*.15;
    step+=dt*13*speedScale;
    const eyeHeight=crouched?1.10:1.64;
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
  const asset=await fetch(new URL("./"+file+"?v=6",import.meta.url));
  if(!asset.ok) throw new Error("Could not load the arenas.");
  return asset.json();
}
try{
  const maps=await mapAsset("maps.json");
  const worlds=await Promise.all(maps.map(({file})=>mapAsset(file)));
  for(const [i,{id}] of maps.entries()) arenas.set(id,worlds[i]);
  $("map").replaceChildren(new Option("Random each round","random"),
    ...[...arenas].filter(([,world])=>!world.extraction).map(([id,world])=>new Option(world.name,id)));
  arena=arenas.values().next().value;
  renderer=makeRenderer(canvas,arena,$("nametags"));
  requestAnimationFrame(frame);
  void restoreSeat();
}catch(error){
  console.error(error);
  text("entry-error",error.message);
}
