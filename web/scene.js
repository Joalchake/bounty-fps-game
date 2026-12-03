const vertex = `
attribute vec3 position;
attribute vec3 normal;
attribute vec3 color;
attribute float material;
uniform vec3 eye;
uniform vec3 right;
uniform vec3 up;
uniform vec3 forward;
uniform vec2 scale;
varying vec3 where;
varying vec3 facing;
varying vec3 paint;
varying float style;
varying float distanceToEye;
const float nearClip=.08;
const float farClip=460.;
void main(){
  vec3 offset=position-eye;
  float d=dot(offset,forward);
  float depth=(d*(farClip+nearClip)-2.*farClip*nearClip)/(farClip-nearClip);
  gl_Position=vec4(dot(offset,right)*scale.x,dot(offset,up)*scale.y,depth,d);
  where=position;
  facing=normal;
  paint=color;
  style=material;
  distanceToEye=length(offset);
}`;
const fragment = `
precision highp float;
varying vec3 where;
varying vec3 facing;
varying vec3 paint;
varying float style;
varying float distanceToEye;
uniform float lightLevel;
float noise(vec2 p){return fract(sin(dot(p,vec2(127.1,311.7)))*43758.5453);}
void main(){
  vec3 sun=normalize(vec3(-.48,.87,-.52));
  float diffuse=max(0.,dot(facing,sun));
  float grain=noise(floor(where.xz*18.0+where.y*vec2(17.,21.)))*.15+.89;
  vec3 albedo=paint;
  float dark=1.;
  if(style<.5){
    vec2 block=fract((where.xz+.1)/5.);
    dark*=.83+.12*smoothstep(.0,.013,min(min(block.x,1.-block.x),min(block.y,1.-block.y)));
    dark*=.91+.17*noise(floor(where.xz/5.));
  }else if(style<1.5){
    float panel=abs(facing.x)>.5 ? where.z : where.x;
    float grooves=cos(panel*17.);
    dark*=.92+.11*grooves;
    dark*=.89+.12*smoothstep(0.,.05,abs(fract(where.y/2.8)-.5));
  }else if(style<2.5){
    float panel=abs(facing.x)>.5 ? where.z : where.x;
    dark*=.9+.12*smoothstep(.01,.06,abs(fract(panel/.72)-.5));
    dark*=.86+.13*smoothstep(0.,.22,where.y);
  }else if(style>4.5 && style<5.5){
    float stripe=step(.5,fract((where.x+where.z)*1.2));
    albedo=mix(vec3(.12,.12,.10),paint,stripe);
  }
  vec3 lit=albedo*dark*grain*(.52+.52*diffuse)*lightLevel;
  if(style>3.5 && style<4.5){lit=albedo;}
  float fog=1.-exp(-max(0.,distanceToEye-11.)*.009);
  lit=mix(lit,vec3(.60,.63,.54),fog*.86);
  gl_FragColor=vec4(lit,1.);
}`;

const styles={cargo:1,shed:2,wall:2,roof:3,barrier:2,plant:3,crate:1,perimeter:2,distant:2,lamp:3};
const n0=[0,1,0];
const verticesPerFace=[0,1,2,0,2,3];
const palette=new Map();
function rgb(hex){
  if(Array.isArray(hex)) return hex;
  if(!palette.has(hex)) palette.set(hex,[1,3,5].map(i=>parseInt(hex.slice(i,i+2),16)/255));
  return palette.get(hex);
}
function quad(mesh,points,normal,color,style=3){
  const c=rgb(color);
  for(const i of verticesPerFace){
    const v=points[i];
    mesh.push(v[0],v[1],v[2],normal[0],normal[1],normal[2],c[0],c[1],c[2],style);
  }
}
function flat(mesh,x,z,w,d,y,color,style){
  quad(mesh,[[x-w/2,y,z-d/2],[x-w/2,y,z+d/2],[x+w/2,y,z+d/2],[x+w/2,y,z-d/2]],n0,color,style);
}

function box(mesh,x,z,w,d,h,color,style=3,y=0,angle=0){
  const points=[[-w/2,y,-d/2],[w/2,y,-d/2],[w/2,y,d/2],[-w/2,y,d/2],[-w/2,y+h,-d/2],[w/2,y+h,-d/2],[w/2,y+h,d/2],[-w/2,y+h,d/2]];
  const si=Math.sin(angle),co=Math.cos(angle);
  function rotate([a,b,c]){return [a*co+c*si,b,c*co-a*si];}
  const v=points.map(rotate).map(([a,b,c])=>[x+a,b,z+c]);
  const faces=[
    [[0,1,5,4],[0,0,-1]],[[1,2,6,5],[1,0,0]],[[2,3,7,6],[0,0,1]],[[3,0,4,7],[-1,0,0]],[[4,5,6,7],n0],[[3,2,1,0],[0,-1,0]]
  ];
  for(const [indices,normal] of faces) quad(mesh,indices.map(i=>v[i]),rotate(normal),color,style);
}

function yardDetails(mesh,b){
  if(b.kind==="cargo"){
    const longX=b.w>b.d;
    const run=(a,lift)=>box(mesh,b.x+(longX?0:a),b.z+(longX?a:0),longX?b.w+.08:.085,longX?.085:b.d+.08,.11,"#474638",3,b.y+lift);
    for(const side of [-1,1]){
      run(side*(longX?b.d:b.w)/2,.08);
      run(side*(longX?b.d:b.w)/2,b.h-.14);
    }
    for(const sx of [-1,1])for(const sz of [-1,1]){
      box(mesh,b.x+sx*b.w/2,b.z+sz*b.d/2,.13,.13,b.h,"#6e6a55",3,b.y);
    }
  }
  if(b.kind==="shed" && b.h>4){
    const alongX=b.w>b.d;
    const run=alongX?b.w:b.d;
    if(run<4) return;
    for(const side of [-1,1]){
      const thickness=alongX?b.d:b.w;
      const offset=side*(thickness/2+.012);
      const x=b.x+(alongX?0:offset),z=b.z+(alongX?offset:0);
      box(mesh,x,z,alongX?run:.06,alongX?.06:run,.13,"#474f45",3,b.y+b.h-.28);
      box(mesh,x,z,alongX?run:.05,alongX?.05:run,.28,"#62645a",3,.04);
      for(let u=-run/2+1.65;u<run/2-1.2;u+=3.7){
        const wx=x+(alongX?u:0),wz=z+(alongX?0:u);
        const wy=b.y+b.h-1.51;
        box(mesh,wx,wz,alongX?1.56:.09,alongX?.09:1.56,.62,"#545b51",3,wy);
        box(mesh,wx+(alongX?0:side*.05),wz+(alongX?side*.05:0),alongX?1.31:.06,alongX?.06:1.31,.44,"#929789",3,wy+.08);
      }
    }
  }
  if(b.kind==="roof"){
    const x=b.x+b.w*.24,z=b.z-b.d*.18,y=b.y+b.h;
    box(mesh,x,z,1.5,1.25,.64,"#6d7264",3,y);
    box(mesh,x,z,1.64,1.4,.14,"#575d51",3,y+.64);
    if(b.w>18) box(mesh,b.x-b.w*.28,b.z,1.5,4.2,.33,"#828b80",3,y);
  }
  if(b.kind==="barrier"){
    box(mesh,b.x,b.z,b.w+.025,b.d+.025,.16,"#b49049",5,b.h-.22);
  }
  if(b.kind==="lamp"){
    box(mesh,b.x,b.z,.46,.46,.55,"#777763");
    box(mesh,b.x,b.z+.47,.09,1.1,.1,"#5a625a",3,b.h-.07);
    box(mesh,b.x,b.z+.91,.51,.4,.12,"#e1d5a7",4,b.h-.12);
  }
}

function buildYard(arena){
  const mesh=[];
  const {x,z:depth}=arena.bounds;
  flat(mesh,0,0,5*x,5*depth,-.02,arena.ground,0);
  for(const [i,b] of arena.aprons.entries()) flat(mesh,b.x,b.z,b.w,b.d,-.012+i*.001,b.c,0);
  for(const center of arena.tracks){
    for(const rail of [center-1.35,center+1.35]) flat(mesh,rail,0,.12,depth*2,.015,"#a99a7d",3);
    for(let z=3-depth;z<depth-3;z+=1.8) flat(mesh,center,z,3.45,.23,.005,"#494f45",3);
  }
  if(arena.tracks.length){
    for(let z=4-depth;z<depth-4;z+=5.4){
      flat(mesh,1,z,.13,1.95,.002,"#b2a171",3);
      flat(mesh,-3.05,z,.08,2.65,.002,"#9a9275",3);
      flat(mesh,5.05,z,.08,2.65,.002,"#9a9275",3);
    }
  }
  for(const b of arena.boxes){
    if(b.solid || b.kind==="roof"){
      const shift=(b.y+b.h)*.46;
      flat(mesh,b.x+shift*.55,b.z+shift*.55,b.w+shift,b.d+shift,.004+b.h*.00015,"#50574c",0);
    }
    box(mesh,b.x,b.z,b.w,b.d,b.h,b.c,styles[b.kind]??3,b.y);
    yardDetails(mesh,b);
  }
  for(const exit of arena.extractions??[]){
    const color="#83d4a0";
    for(let i=0;i<24;i++){
      const angle=Math.PI*i/12;
      const x=exit.x+Math.sin(angle)*exit.radius;
      const z=exit.z+Math.cos(angle)*exit.radius;
      box(mesh,x,z,.2,exit.radius*.19,.095,color,4,.035,angle+Math.PI/2);
    }
    for(const side of [-1,1]){
      const x=exit.x+side*2.35;
      box(mesh,x,exit.z,.31,.31,3,"#4a5746");
      box(mesh,x,exit.z,.38,.38,.28,color,4,2.95);
    }
    box(mesh,exit.x,exit.z,4.9,.2,.17,color,4,2.95);
  }
  for(let angle=0;angle<Math.PI*2;angle+=.15){
    const x=Math.sin(angle)*(arena.bounds.x+52),z=Math.cos(angle)*(depth+55);
    const height=8+8*Math.sin(angle*9)**2+7*Math.cos(angle*4)**2;
    const a=[x-15,0,z-10],b=[x-3,height,z],c=[x+15,0,z+10],d=[x+8,height*.62,z+8];
    quad(mesh,[a,b,d,c],[.22,.8,.3],"#788474",3);
  }
  return mesh;
}

function actor(mesh,p,now){
  const {x,y,z,yaw}=p;
  const shield=now<p.spawned+5000;
  const team=p.team===1?"#f0ab4a":p.team===2?"#68d9cf":"#e28e51";
  const shell=shield?"#8ce6d5":team;
  const rotate=(a,c)=>[x+a*Math.cos(yaw)+c*Math.sin(yaw),z+c*Math.cos(yaw)-a*Math.sin(yaw)];
  const heightScale=p.crouched?1.24/1.78:1;
  function segment(dx,dz,w,d,h,bottom,color,style=3){
    const [sx,sz]=rotate(dx,dz);
    box(mesh,sx,sz,w,d,h*heightScale,color,style,y+bottom*heightScale,yaw);
  }
  segment(0,0,.56,.32,.64,.58,"#424b42");
  segment(0,-.08,.58,.19,.29,.79,shell,shield?4:3);
  segment(0,0,.39,.37,.50,1.28,"#5b6257");
  segment(0,-.19,.32,.035,.11,1.56,shield?"#aeffec":"#e5c490",4);
  for(const sign of [-1,1]){
    segment(sign*.31,0,.18,.26,.25,1.02,shell);
    segment(sign*.31,-.12,.13,.35,.17,.86,"#484b42");
    segment(sign*.15,0,.17,.24,.56,.04,"#363f3b");
    segment(sign*.15,-.055,.18,.35,.11,.03,"#242b29");
  }
  if(p.weapon==="knife"){
    const [handX,handZ]=rotate(.27,-.38);
    blade(mesh,handX,y+.93*heightScale,handZ,yaw,.68);
  }else{
    segment(.24,-.37,.13,.61,.15,.88,shell);
  }
  if(shield) flat(mesh,x,z,1.02,.90,.025,"#66b6a6",4);
}

function arenaLine(mesh,zone){
  for(const sign of [-1,1]){
    flat(mesh,sign*zone.x,0,.14,zone.z*2,.033,"#b98b51",5);
    flat(mesh,0,sign*zone.z,zone.x*2,.14,.033,"#b98b51",5);
    for(let z=-zone.z+3;z<zone.z;z+=8) box(mesh,sign*zone.x,z,.07,.15,.33,"#e9b56a",4);
    for(let x=-zone.x+3;x<zone.x;x+=8) box(mesh,x,sign*zone.z,.15,.07,.33,"#e9b56a",4);
  }
}

function raidLoot(mesh,loot){
  const {x,z,kind}=loot;
  if(kind==="body"){
    box(mesh,x,z,.62,1.44,.24,"#454744",3,0,.4);
    box(mesh,x-.25,z-.58,.31,.34,.27,"#5e6759",3,0,.4);
    box(mesh,x+.28,z+.21,.58,.73,.33,"#8f5e54",3,0,.4);
    box(mesh,x+.27,z+.21,.38,.47,.045,"#f09282",4,.33,.4);
    return;
  }
  box(mesh,x,z,1.15,.74,.5,"#665741",2);
  box(mesh,x,z,1.19,.78,.12,"#d39b55",3,.48);
  box(mesh,x,z+.39,.25,.08,.23,"#f6c780",4,.3);
  for(const side of [-1,1]) box(mesh,x+side*.37,z,.11,.785,.045,"#e9b86a",4,.6);
}

function blade(mesh,x,y,z,yaw,size=1){
  const si=Math.sin(yaw),co=Math.cos(yaw);
  const place=(a,b,c)=>[x+(a*co+c*si)*size,y+b*size,z+(c*co-a*si)*size];
  const [handleX,,handleZ]=place(0,0,.08);
  box(mesh,handleX,handleZ,.075*size,.19*size,.058*size,"#48443b",3,y,yaw);
  const [guardX,,guardZ]=place(0,0,-.02);
  box(mesh,guardX,guardZ,.15*size,.04*size,.056*size,"#bba770",3,y,yaw);
  const outline=[[-.054,-.03],[.054,-.03],[.025,-.29],[-.042,-.43]];
  const top=outline.map(([a,c])=>place(a,.048,c));
  const bottom=outline.map(([a,c])=>place(a,.012,c));
  quad(mesh,top,n0,"#d9e4d6",4);
  quad(mesh,bottom,[0,-1,0],"#bbc6bf",4);
  for(let i=0;i<outline.length;i++){
    const next=(i+1)%outline.length;
    quad(mesh,[top[i],top[next],bottom[next],bottom[i]],n0,"#b3bfb3",4);
  }
}

function model(mesh,weapon,travel,recoil,step){
  const bob=Math.sin(step)*.012*travel;
  const y=-.48+bob+recoil*.052;
  const z=-.72+recoil*.18;
  const x=.29+Math.cos(step*.55)*.012*travel;
  if(weapon==="knife"){
    const thrust=Math.sin(recoil*Math.PI);
    box(mesh,x+.04,z+.16,.16,.32,.13,"#4b5444",3,y-.055,-.15);
    blade(mesh,x-.09*thrust,y+.035+.08*thrust,z-.2*thrust,-.36-.75*thrust,1.38);
    return;
  }
  const color={pulse:"#67784e",scatter:"#9a673d",rail:"#547777"}[weapon];
  box(mesh,x,z,.23,.63,.17,color,3,y,-.055);
  box(mesh,x,z-.29,.14,.48,.11,"#393e37",3,y+.045,-.055);
  box(mesh,x,z-.53,.19,.12,.14,"#70796b",3,y+.029,-.055);
  box(mesh,x,z+.09,.15,.16,.19,"#333b33",3,y-.13,-.055);
  box(mesh,x+.09,z+.22,.17,.37,.18,"#4b5444",3,y-.17,-.12);
  box(mesh,x-.088,z-.10,.13,.26,.115,"#6b644e",3,y-.055,-.15);
  box(mesh,x,z-.15,.103,.16,.042,"#d6b879",4,y+.17);
  if(recoil>.76) box(mesh,x-.012,z-.65,.074,.19,.082,"#f0cb86",4,y+.062);
}

export const firstPersonFov=1.15;

export function makeRenderer(canvas,arena,nametags){
  const gl=canvas.getContext("webgl",{alpha:true,antialias:true,powerPreference:"high-performance"});
  if(!gl) throw new Error("This browser needs WebGL to play.");
  const program=gl.createProgram();
  for(const [type,code] of [[gl.VERTEX_SHADER,vertex],[gl.FRAGMENT_SHADER,fragment]]){
    const shader=gl.createShader(type);
    gl.shaderSource(shader,code);
    gl.compileShader(shader);
    if(!gl.getShaderParameter(shader,gl.COMPILE_STATUS)) throw new Error(gl.getShaderInfoLog(shader));
    gl.attachShader(program,shader);
  }
  gl.linkProgram(program);
  if(!gl.getProgramParameter(program,gl.LINK_STATUS)) throw new Error(gl.getProgramInfoLog(program));
  gl.useProgram(program);
  const staticBuffer=gl.createBuffer();
  const lootBuffer=gl.createBuffer();
  const dynamicBuffer=gl.createBuffer();
  const lineBuffer=gl.createBuffer();
  const labels=new Map();
  let staticVertices=0;
  let previousLoot, lootKey="", lootVertices=0;
  function setArena(next){
    const mesh=new Float32Array(buildYard(next));
    gl.bindBuffer(gl.ARRAY_BUFFER,staticBuffer);
    gl.bufferData(gl.ARRAY_BUFFER,mesh,gl.STATIC_DRAW);
    staticVertices=mesh.length/10;
  }
  setArena(arena);
  const attributes=[["position",3,0],["normal",3,12],["color",3,24],["material",1,36]].map(([name,size,offset])=>[gl.getAttribLocation(program,name),size,offset]);
  for(const [index] of attributes) gl.enableVertexAttribArray(index);
  const uniforms=Object.fromEntries(["eye","right","up","forward","scale","lightLevel"].map(name=>[name,gl.getUniformLocation(program,name)]));
  gl.enable(gl.DEPTH_TEST);
  gl.clearColor(0,0,0,0);
  function view(camera,fov,light,zoom=1){
    const {x,y,z,yaw,pitch}=camera;
    const sy=Math.sin(yaw),cy=Math.cos(yaw),sp=Math.sin(pitch),cp=Math.cos(pitch);
    const scale=zoom/Math.tan(fov/2);
    const right=[cy,0,sy],up=[-sy*sp,cp,cy*sp],forward=[sy*cp,sp,-cy*cp];
    const horizontalScale=scale*canvas.height/canvas.width;
    gl.uniform3f(uniforms.eye,x,y,z);
    gl.uniform3f(uniforms.right,...right);
    gl.uniform3f(uniforms.up,...up);
    gl.uniform3f(uniforms.forward,...forward);
    gl.uniform2f(uniforms.scale,horizontalScale,scale);
    gl.uniform1f(uniforms.lightLevel,light);
    return {right,up,forward,horizontalScale,scale};
  }
  function renderNametags(camera,frame,view,width,height){
    const mode=frame.state?.settings.mode;
    const visible=frame.firstPerson&&mode!=="extraction";
    for(const [id,label] of labels){
      if(!visible||id===frame.subject||!frame.players.get(id)?.alive){
        label.remove();
        labels.delete(id);
      }
    }
    if(!visible) return;
    // Project the same head positions as the 3D view onto a layer above the canvas.
    for(const p of frame.players.values()){
      if(!p.alive||p.id===frame.subject) continue;
      const dx=p.x-camera.x,dy=p.y+(p.crouched?1.24:1.78)+.26-camera.y,dz=p.z-camera.z;
      const dot=([x,y,z])=>dx*x+dy*y+dz*z;
      const depth=dot(view.forward);
      const x=dot(view.right)*view.horizontalScale/depth;
      const y=dot(view.up)*view.scale/depth;
      let label=labels.get(p.id);
      if(depth<=.08||Math.abs(x)>1||Math.abs(y)>1){
        if(label) label.hidden=true;
        continue;
      }
      if(!label){
        label=document.createElement("span");
        label.className="nametag player-team";
        const wanted=document.createElement("small");
        wanted.className="nametag-wanted";
        const name=document.createElement("span");
        name.textContent=p.name;
        label.append(wanted,name);
        labels.set(p.id,label);
        nametags.append(label);
      }
      label.hidden=false;
      label.dataset.team=p.team;
      const wanted=label.firstElementChild;
      wanted.hidden=mode==="duel"||p.bounty!==frame.state.mostWanted;
      if(!wanted.hidden){
        const value="WANTED · "+p.bounty;
        if(wanted.textContent!==value) wanted.textContent=value;
      }
      label.style.transform=`translate3d(${(x+1)*width/2}px,${(1-y)*height/2}px,0) translate(-50%,-100%)`;
    }
  }
  function draw(buffer,count,mode,mesh=null){
    if(!count) return;
    gl.bindBuffer(gl.ARRAY_BUFFER,buffer);
    if(mesh) gl.bufferData(gl.ARRAY_BUFFER,new Float32Array(mesh),gl.DYNAMIC_DRAW);
    for(const [index,size,offset] of attributes) gl.vertexAttribPointer(index,size,gl.FLOAT,false,40,offset);
    gl.drawArrays(mode,0,count);
  }
  function drawLoot(loot){
    if(loot!==previousLoot){
      previousLoot=loot;
      const key=loot?.map(({id,x,z})=>`${id}:${x},${z}`).join("|")??"";
      if(key!==lootKey){
        lootKey=key;
        const mesh=[];
        for(const point of loot??[]) raidLoot(mesh,point);
        lootVertices=mesh.length/10;
        gl.bindBuffer(gl.ARRAY_BUFFER,lootBuffer);
        gl.bufferData(gl.ARRAY_BUFFER,new Float32Array(mesh),gl.STATIC_DRAW);
      }
    }
    draw(lootBuffer,lootVertices,gl.TRIANGLES);
  }
  function render(camera,frame){
    const dpi=Math.min(1.5,window.devicePixelRatio||1);
    const clientWidth=canvas.clientWidth,clientHeight=canvas.clientHeight;
    const width=Math.max(1,Math.round(clientWidth*dpi)),height=Math.max(1,Math.round(clientHeight*dpi));
    if(canvas.width!==width||canvas.height!==height){canvas.width=width;canvas.height=height;}
    gl.viewport(0,0,width,height);
    gl.clear(gl.COLOR_BUFFER_BIT|gl.DEPTH_BUFFER_BIT);
    const projection=view(camera,frame.firstPerson?firstPersonFov:1.0,1.06,frame.zoom);
    renderNametags(camera,frame,projection,clientWidth,clientHeight);
    draw(staticBuffer,staticVertices,gl.TRIANGLES);
    if(!frame.state) return;
    drawLoot(frame.state.loot);
    const activeMesh=[];
    arenaLine(activeMesh,frame.state.zone);
    for(const p of frame.players.values()) if(p.alive && (p.id!==frame.subject || !frame.firstPerson)) actor(activeMesh,p,frame.now);
    const progress=Math.min(1,(frame.now-frame.state.now)/32);
    for(const knife of frame.knives){
      const [x,y,z]=knife.position.map((part,i)=>knife.previous[i]+(part-knife.previous[i])*progress);
      const yaw=Math.atan2(-knife.direction[0],-knife.direction[2]);
      blade(activeMesh,x,y,z,yaw,1.5);
    }
    draw(dynamicBuffer,activeMesh.length/10,gl.TRIANGLES,activeMesh);
    const trails=[];
    for(const shot of frame.state.shots??[]){
      if(shot.kind||frame.now-shot.at>145||shot.by===frame.subject) continue;
      for(const p of [shot.from,shot.to]) trails.push(...p,0,1,0,1,.72,.38,4);
    }
    draw(lineBuffer,trails.length/10,gl.LINES,trails);
    if(frame.firstPerson&&frame.zoom===1){
      gl.clear(gl.DEPTH_BUFFER_BIT);
      view({x:0,y:0,z:0,yaw:0,pitch:0},.93,1.04);
      const held=[];
      model(held,frame.weapon,frame.travel,frame.recoil,frame.step);
      draw(dynamicBuffer,held.length/10,gl.TRIANGLES,held);
    }
  }
  return {render,setArena};
}
