import {signalingOrigin} from "./lan-config.js?v=7";

const delay = ms => new Promise(resolve => setTimeout(resolve, ms));
const failure = (message,status) => Object.assign(new Error(message), {status});

export function lanCode(ip) {
  const parts = ip.trim().split(".");
  if (parts.length !== 4 || parts.some(part => !/^(0|[1-9][0-9]{0,2})$/.test(part) || Number(part) > 255)) return "";
  const [a,b,c,d] = parts.map(Number);
  if (a === 10) return String(10000000 + (b*256+c)*256+d);
  if (a === 172 && b >= 16 && b <= 31) return String(26777216 + ((b-16)*256+c)*256+d);
  if (a === 192 && b === 168) return String(27825792 + c*256+d);
  return "";
}

function localSDP(sdp) {
  const lines = sdp.split(/\r?\n/);
  let candidates = 0;
  const filtered = lines.filter(line => {
    if (!line.startsWith("a=candidate:")) return true;
    const fields = line.split(" ");
    const host = fields[4] ?? "";
    if (fields[6] !== "typ" || fields[7] !== "host" || !(lanCode(host) || /^[0-9a-f-]+\.local$/i.test(host))) return false;
    candidates++;
    return true;
  });
  if (!candidates) throw new Error("No usable LAN address was found. Check your network connection.");
  return filtered.join("\r\n");
}

async function localDescription(peer, description) {
  await peer.setLocalDescription(description);
  for (let attempt = 0; peer.iceGatheringState !== "complete" && attempt < 70; attempt++) await delay(100);
  return localSDP(peer.localDescription.sdp);
}

async function signal(payload) {
  if (!signalingOrigin && location.hostname.endsWith(".github.io")) {
    throw new Error("Set the signaling relay URL in lan-config.js before publishing on GitHub Pages.");
  }
  const endpoint = new URL("/_signal/", signalingOrigin || location.origin);
  const response = await fetch(endpoint, {method:"POST", headers:{"Content-Type":"application/json"},
    body:JSON.stringify(payload), cache:"no-store", credentials:"omit", signal:AbortSignal.timeout(6000),
    keepalive:payload.type==="close"});
  const result = await response.json().catch(() => ({}));
  if (!response.ok) throw failure(result.error || "Could not reach the signaling relay.", response.status);
  return result;
}

let wasmStart;
async function loadGame() {
  if (!wasmStart) wasmStart = (async () => {
    const memory = new Map();
    globalThis.yardReadStash = token => {
      try { return localStorage.getItem("yard-stash-"+token) ?? ""; }
      catch { return memory.get(token) ?? ""; }
    };
    globalThis.yardWriteStash = (token,data) => {
      try { localStorage.setItem("yard-stash-"+token,data); }
      catch (error) {
        if (error.name !== "SecurityError") return false;
        memory.set(token,data);
      }
      return true;
    };
    await import("./wasm_exec.js?v=8");
    const response = await fetch(new URL("./game.wasm?v=8",import.meta.url));
    if (!response.ok) throw new Error("The browser game is missing. Build the WebAssembly files before hosting.");
    const go = new globalThis.Go();
    const {instance} = await WebAssembly.instantiate(await response.arrayBuffer(),go.importObject);
    void go.run(instance).catch(console.error);
    if (!globalThis.yardGameRequest) throw new Error(globalThis.yardGameError || "The browser game did not start.");
  })().catch(error => {
    wasmStart = undefined;
    throw error;
  });
  return wasmStart;
}

function gameRequest(route,body) {
  const result = globalThis.yardGameRequest(route,JSON.stringify(body));
  return {status:result.status, data:JSON.parse(result.body)};
}

function readResult({status,data}) {
  if (status !== 200) throw failure(data.error || "The LAN request failed.",status);
  return data;
}

export function createLANTransport() {
  let host, guest, sequence = 0;

  function localRequest(room,route,body) {
    const result = gameRequest(route,{...body,code:room.gameCode});
    if (result.data.code) result.data.code = room.code;
    return result;
  }

  async function answer(room, offer) {
    if (room.peers.size >= 15) return;
    const peer = new RTCPeerConnection({iceServers:[]});
    room.peers.add(peer);
    let token, channel;
    function close() {
      if (!room.peers.delete(peer)) return;
      if (token) localRequest(room,"poll",{token,action:{type:"leave"}});
      peer.close();
    }
    peer.addEventListener("connectionstatechange",() => {
      if (["failed","closed"].includes(peer.connectionState)) close();
    });
    peer.addEventListener("datachannel",event => {
      if (channel) {
        event.channel.close();
        return;
      }
      channel = event.channel;
      channel.addEventListener("close",close);
      channel.addEventListener("message",event => {
        if (typeof event.data !== "string" || event.data.length > 4096) return;
        let message;
        try { message = JSON.parse(event.data); } catch { return; }
        if (!message?.body || !Number.isSafeInteger(message.id)) return;
        const {id,route,body} = message;
        if (route === "join" && !token) {
          const result = localRequest(room,route,body);
          if (result.status === 200) token = result.data.token;
          channel.send(JSON.stringify({id,...result}));
        } else if (route === "poll" && token && body.token === token) {
          const result = localRequest(room,route,body);
          channel.send(JSON.stringify({id,...result}));
          if (body.action?.type === "leave") token = undefined;
        } else {
          channel.send(JSON.stringify({id,status:401,data:{error:"Your seat expired. Join the lobby again."}}));
        }
      });
    });
    try {
      await peer.setRemoteDescription({type:"offer",sdp:localSDP(offer.sdp)});
      const sdp = await localDescription(peer,await peer.createAnswer());
      await signal({type:"answer",code:room.code,key:room.key,ticket:offer.ticket,sdp});
      setTimeout(() => { if (channel?.readyState !== "open") close(); },20000);
    } catch { close(); }
  }

  async function accept(room) {
    while (host === room) {
      try {
        const data = await signal({type:"poll",code:room.code,key:room.key});
        if (host === room) for (const offer of data.offers ?? []) void answer(room,offer);
      } catch (error) {
        if (host === room && (error.status === 404 || error.status === 401)) {
          try { room.key = (await signal({type:"host",code:room.code})).key; } catch { /* Retry after a relay outage. */ }
        }
      }
      await delay(800);
    }
  }

  function guestRequest(route,body) {
    const current = guest;
    if (current?.channel.readyState !== "open") {
      return Promise.reject(failure("Connection to the host closed. Join the lobby again.",401));
    }
    const id = ++sequence;
    return new Promise((resolve,reject) => {
      const timer = setTimeout(() => {
        current.pending.delete(id);
        reject(new Error("The host is not responding."));
      },4000);
      current.pending.set(id,{resolve,reject,timer});
      try { current.channel.send(JSON.stringify({id,route,body})); }
      catch (error) {
        clearTimeout(timer);
        current.pending.delete(id);
        reject(error);
      }
    });
  }

  function shutGuest(current) {
    for (const {reject,timer} of current.pending.values()) {
      clearTimeout(timer);
      reject(failure("Connection to the host closed. Join the lobby again.",401));
    }
    current.pending.clear();
    current.peer.close();
    if (guest === current) guest = undefined;
  }

  async function join(body) {
    const peer = new RTCPeerConnection({iceServers:[]});
    const channel = peer.createDataChannel("bounty-yard");
    const current = {peer,channel,pending:new Map()};
    guest = current;
    channel.addEventListener("message",event => {
      let response;
      try { response = JSON.parse(event.data); } catch { return; }
      const request = current.pending.get(response?.id);
      if (!request) return;
      current.pending.delete(response.id);
      clearTimeout(request.timer);
      try { request.resolve(readResult(response)); }
      catch (error) { request.reject(error); }
    });
    channel.addEventListener("close",() => shutGuest(current),{once:true});
    try {
      const sdp = await localDescription(peer,await peer.createOffer());
      const {ticket} = await signal({type:"join",code:body.code,sdp});
      for (let attempt = 0; attempt < 25; attempt++) {
        const answer = await signal({type:"wait",code:body.code,ticket});
        if (answer.sdp) {
          await peer.setRemoteDescription({type:"answer",sdp:localSDP(answer.sdp)});
          break;
        }
        await delay(600);
      }
      for (let attempt = 0; channel.readyState === "connecting" && attempt < 100; attempt++) await delay(100);
      if (channel.readyState !== "open") throw new Error("Could not connect directly. Make sure both devices are on the same LAN.");
      return await guestRequest("join",body);
    } catch (error) {
      shutGuest(current);
      throw error;
    }
  }

  return {
    async post(route,body){
      if (route === "create") {
        const code = lanCode(body.ip || "");
        if (!code) throw new Error("Enter your private LAN IPv4 address, for example 192.168.1.23.");
        await loadGame();
        const room = {code,key:(await signal({type:"host",code})).key,peers:new Set()};
        try {
          const result = readResult(gameRequest(route,body));
          room.gameCode = result.code;
          host = room;
          void accept(room);
          return {...result,code};
        } catch (error) {
          void signal({type:"close",code,key:room.key}).catch(() => {});
          throw error;
        }
      }
      if (route === "join") return join(body);
      if (host) return readResult(localRequest(host,route,body));
      return guestRequest(route,body);
    },
    close(){
      if (host) {
        const room = host;
        host = undefined;
        for (const peer of room.peers) peer.close();
        room.peers.clear();
        void signal({type:"close",code:room.code,key:room.key}).catch(() => {});
      }
      if (guest) shutGuest(guest);
    }
  };
}
