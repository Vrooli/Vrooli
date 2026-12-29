/** The look. Light first, then surface. Every pattern is worked out per pixel, so nothing is ever blurred or downloaded. */
import { MAT } from './geo.js';

export const GLSL_COMMON=`#version 300 es
precision highp float;precision highp int;precision highp sampler2DShadow;
uniform float uT;uniform vec3 uL,uSun,uAmbS,uAmbG,uFog,uZen,uMid,uHor,uGlowC;uniform vec4 uSky;/* stars, clouds, aurora, haze */uniform vec3 uEye;uniform vec4 uF;/* focus distance, fog strength, underwater, night */
float h1(vec2 p){p=fract(p*vec2(123.34,456.21));p+=dot(p,p+45.32);return fract(p.x*p.y);}
float vn(vec2 p){vec2 i=floor(p),f=fract(p);f=f*f*(3.-2.*f);return mix(mix(h1(i),h1(i+vec2(1,0)),f.x),mix(h1(i+vec2(0,1)),h1(i+vec2(1,1)),f.x),f.y);}
float fb(vec2 p){float s=0.,a=.5;for(int i=0;i<5;i++){s+=a*vn(p);p=p*2.03+vec2(17.1,9.2);a*=.5;}return s;}
vec3 skyAt(vec3 d){float e=d.y*5.2+.12,k=clamp(e,0.,1.);vec3 c=mix(uHor,uMid,smoothstep(0.,.42,k));c=mix(c,uZen,smoothstep(.3,1.,k));
 float g=max(0.,dot(normalize(d.xy*vec2(1.,1.)-uGlowC.xy),vec2(0.))+1.-length((d.xy-uGlowC.xy)*vec2(1.,1.35))*5.5);c+=uSun*.10*g*g;
 if(uSky.y>0.){vec2 q=vec2(d.x*7.+uT*.004,d.y*26.);float n=fb(q+fb(q*.6)*.9);float m=smoothstep(.5,.86,n)*smoothstep(-.02,.09,d.y)*uSky.y;c=mix(c,mix(uHor,uSun*.32+uMid*.6,smoothstep(.45,.9,n))*1.12,m*.7);}
 return c;}
vec3 fogged(vec3 c,vec3 p){vec3 v=p-uEye;float l=length(v),f=1.-exp(-max(0.,l-uF.x-120.)*uF.y);vec3 d=v/l;return mix(c,mix(uFog,skyAt(vec3(d.x,max(d.y,.004),d.z)),.55),clamp(f,0.,1.));}
`;
export const VS_SOLID=GLSL_COMMON+`
layout(location=0)in vec3 aP;layout(location=1)in vec4 aN;layout(location=2)in vec4 aC;layout(location=3)in uvec4 aM;layout(location=4)in uint aR;layout(location=5)in vec4 iP;layout(location=6)in vec4 iT;
uniform mat4 uVP,uM,uSM;uniform sampler2D uSt;uniform vec4 uIsle;/* centre x, z, radius, hole */uniform vec4 uHinge;/* left x, right x, angle, wind */uniform int uKind;uniform float uBase;
out vec3 vP,vN,vL,vH;out vec4 vC,vS,vR;out vec3 vI;flat out ivec3 vM;out float vRise;
mat2 rot(float a){float c=cos(a),s=sin(a);return mat2(c,-s,s,c);}
void main(){vec3 p=aP,n=aN.xyz;int mv=int(aM.z);float ph=iT.z;vI=aP;vR=vec4(0);
 if(mv==3||mv==4){float x=mv==3?uHinge.x:uHinge.y,a=mv==3?uHinge.z:-uHinge.z;p.x-=x;p.xz=rot(a)*p.xz;n.xz=rot(a)*n.xz;p.x+=x;}
 vec4 s0=vec4(1,0,0,0),s1=vec4(0),s2=vec4(0);
 if(uKind==3){int r=int(aR);s0=texelFetch(uSt,ivec2(0,r),0);s1=texelFetch(uSt,ivec2(1,r),0);s2=texelFetch(uSt,ivec2(2,r),0);vI=vec3(p.x-s2.x,p.y-s2.y,p.z);vR=vec4(s0.xyz,s0.w);ph=float(r)*1.7;
  if(mv==1){float l=s0.x;p.y+=sin(uT*2.2+ph)*1.1*l;}
  vec3 q=p-vec3(s2.x+s2.z*.5,s2.y+52.,-40.);q*=s1.y;q.xy=rot(s1.z)*q.xy;p=q+vec3(s2.x+s2.z*.5,s2.y+52.,-40.);n.xy=rot(s1.z)*n.xy;p.y+=s1.x;p.x+=s1.w;vH=vec3(s2.z,0,0);}
 if(uKind==2){float a=iT.x;p.xz=rot(a)*p.xz;n.xz=rot(a)*n.xz;vec3 wa=(uM*vec4(iP.xyz,1)).xyz;float r=distance(wa.xz,uIsle.xy),k=smoothstep(uIsle.z,uIsle.z-50.,r)*smoothstep(uIsle.w-10.,uIsle.w+30.,r);if(mv==9){float R=iT.w,q=uT*(46./max(60.,R))+iT.z*6.283;float wag=sin(uT*7.+iT.z*40.)*.35;p.z+=max(0.,-aP.x)*wag*.5;p*=iP.w;float hd=atan(cos(q)*.45,-sin(q));p.xz=rot(-hd)*p.xz;n.xz=rot(-hd)*n.xz;p+=iP.xyz+vec3(cos(q)*R,sin(q*2.+iT.z*9.)*R*.09,sin(q)*R*.45);if(k<.5)p*=0.;}else if(mv==10){float fl=sin(uT*9.+iT.z*40.)*.7*abs(aP.z)*.5;p.y+=fl;float R=iT.w,q=uT*(60./max(60.,R))+iT.z*6.283;p*=iP.w;float hd=atan(cos(q)*.45,-sin(q));p.xz=rot(-hd)*p.xz;p+=iP.xyz+vec3(cos(q)*R,sin(q*2.)*R*.06,sin(q)*R*.45);}else p=p*iP.w*k+iP.xyz;}
 if(mv==7){p.xz=rot(uT*.6)*p.xz;n.xz=rot(uT*.6)*n.xz;}
 if(mv==8){p.xy=rot(-uT*.9)*p.xy;n.xy=rot(-uT*.9)*n.xy;}
 p=(uM*vec4(p,1)).xyz;n=mat3(uM)*n;
 float w=uHinge.w;if(mv==2){float k=max(0.,aP.y)*.012;p.x+=sin(uT*1.3+p.x*.012+p.z*.02)*k*w*2.6;p.z+=cos(uT*1.1+p.x*.02)*k*w*1.4;}
 if(mv==6){float k=aP.y*.09;p.x+=sin(uT*.9+aP.y*.05+iT.z*6.)*k*1.6;p.z+=cos(uT*.7+aP.y*.04+iT.z*6.)*k;}
 if(mv==5){float k=float(aM.w)/255.;p.y+=sin(uT*5.-k*7.+p.x*.02)*k*5.;p.z+=cos(uT*4.-k*6.)*k*6.;}
 vRise=p.y;
 if(uKind==1){vec2 d=p.xz-uIsle.xy;float r=length(d),R=uIsle.z;if(r>R){float t=clamp((r-R)/(R*.9+60.),0.,1.);float wob=.86+.28*vn(d/r*3.+floor(t*7.)*1.7);vec2 u=d/r;p.xz=uIsle.xy+u*R*(1.-pow(t,1.5))*mix(1.,wob,smoothstep(0.,.2,t));p.y=mix(min(p.y,uBase),uBase-R*.92*pow(t,.8)*mix(1.,wob,.6),smoothstep(0.,.02,t));n=vec3(0);}}
 vP=p;vN=n;vC=aC;vM=ivec3(aM.x,aM.y,aM.w);vL=aP;vS=uSM*vec4(p,1);gl_Position=uVP*vec4(p,1);vC.a=iT.y;}`;
export const FS_SOLID=GLSL_COMMON+`
in vec3 vP,vN,vL,vH;in vec4 vC,vS,vR;in vec3 vI;flat in ivec3 vM;in float vRise;
uniform sampler2DShadow uSh;uniform sampler2D uIc;uniform int uKind;uniform vec4 uIsle;uniform vec4 uCut;/* cut z, rise, ghost, spill */uniform vec4 uSpill;/* x0,x1,strength,shadow texel */uniform vec3 uTint;uniform vec4 uLook;/* snow, wet, caustics, still */uniform float uAll;
out vec4 o;
vec3 lin(vec3 c){return c*c*(c*.305+.682)+c*.0125;}
float bump(vec2 p,out float id,float w,float h){float r=floor(p.y/h);p.x+=mod(r,2.)*w*.5+h1(vec2(r,3.))*w*.3;vec2 c=vec2(floor(p.x/w),r),f=vec2(fract(p.x/w)*w,fract(p.y/h)*h);id=h1(c);float e=min(min(f.x,w-f.x),min(f.y,h-f.y));return smoothstep(.2,1.1,e);}
float shadow(vec3 n){vec3 c=vS.xyz/vS.w*.5+.5;if(c.x<0.||c.y<0.||c.x>1.||c.y>1.||c.z>1.)return 1.;float b=.0011+.0034*(1.-max(0.,dot(n,uL)));float s=0.,t=uSpill.w;float a=h1(gl_FragCoord.xy)*6.28;for(int i=0;i<6;i++){float r=sqrt((float(i)+.5)/6.)*2.2,q=a+float(i)*2.4;s+=texture(uSh,vec3(c.xy+vec2(cos(q),sin(q))*r*t,c.z-b));}return s/6.;}
void main(){
 int m=vM.x;vec3 p=vP,a=lin(vC.rgb);float ao=float(vM.y)/255.;
 if(uKind!=3&&vP.z>uCut.x)discard;
 if(uKind==1&&distance(vP.xz,uIsle.xy)<uIsle.w)discard;
 float edge=0.;if(uCut.y<9e3){float d=vRise-uCut.y-sin(vP.x*.08+uT*3.)*2.;if(d>0.){if(uCut.z<.5||mod(gl_FragCoord.x+gl_FragCoord.y,9.)>1.6)discard;o=vec4(uAmbS*3.+vec3(.25,.3,.5),1);return;}edge=smoothstep(-14.,0.,d);}
 vec3 n;if(dot(vN,vN)<.02||uKind==1&&distance(vP.xz,uIsle.xy)>uIsle.z+1.){vec3 g=cross(dFdx(vP),dFdy(vP));float l=length(g);n=l>1e-7?g/l:vec3(0,1,0);}else n=normalize(vN);
 vec3 V=normalize(uEye-p);if(dot(n,V)<0.&&m!=${MAT.leaf})n=-n;
 vec2 uv=abs(n.z)>.6?vP.xy:abs(n.x)>.6?vP.zy:vP.xz;if(m>=20&&m<=30)uv=abs(n.z)>.6?vI.xy:abs(n.x)>.6?vI.zy:vI.xz;
 if(uKind==1)uv*=.09;
 float id=0.,k=1.,sp=.05,gl=14.;vec3 em=vec3(0);float on=uKind==3?vR.x:uAll;
 if(m==${MAT.brick}){k=bump(uv,id,17.,8.);a=mix(a*.62+.015,a*(.84+.32*id),k);}
 else if(m==${MAT.plank}){float r=floor(uv.y/11.);id=h1(vec2(r,7.));float e=fract(uv.y/11.)*11.;k=smoothstep(0.,1.,min(e,11.-e));float g=vn(vec2(uv.x*.05+id*40.,uv.y*1.3));a*=mix(.5,.86+.22*id+.16*g,k);}
 else if(m==${MAT.stone}){k=bump(uv+vec2(vn(uv*.08)*4.,0),id,26.,15.);float g=fb(uv*.09);a=mix(a*.5,a*(.74+.3*id+.34*g),k);}
 else if(m==${MAT.tile}){float r=floor(vP.y/8.);float x=vP.x+vP.z*.6+mod(r,2.)*7.;id=h1(vec2(floor(x/14.),r));float f=fract(vP.y/8.);k=smoothstep(0.,.18,f);a*=mix(.45,.82+.34*id+.1*f,k)*mix(.75,1.,smoothstep(0.,.1,min(fract(x/14.),1.-fract(x/14.))));}
 else if(m==${MAT.thatch}){float g=vn(vec2(vP.x*.9,vP.y*.14))*.6+vn(vec2(vP.x*2.7,vP.y*.3))*.4;a*=.6+.7*g;}
 else if(m==${MAT.log}){float g=vn(vec2(uv.x*.03,uv.y*1.7));a*=.72+.5*g;}
 else if(m==${MAT.plaster}){a*=.93+.12*fb(uv*.05)+.04*vn(uv*1.4);}
 else if(m==${MAT.hull}){vec2 c=vec2(fract(uv.x/52.)*52.,fract(uv.y/56.)*56.);float e=min(min(c.x,52.-c.x),min(c.y,56.-c.y));a*=mix(.7,1.,smoothstep(.2,.9,e));vec2 r=vec2(mod(uv.x,13.)-6.5,e-3.2);a*=1.-.3*smoothstep(1.3,.7,length(r));sp=.35;gl=30.;}
 else if(m==${MAT.earth}){float l=vP.y+fb(vP.xz*.01+vP.xy*.012)*46.;float b=fract(l/64.);a*=.78+.3*smoothstep(.1,.5,b)-.18*smoothstep(.86,.98,b)+.22*vn(vP.xy*.16);vec2 g=vP.xy/23.;vec2 c=floor(g);float s=h1(c);if(s>.78){float d=length((fract(g)-.5)*vec2(1.,1.5));a=mix(a,a*1.5+.03,smoothstep(.34*s,.26*s,d));}}
 else if(m==${MAT.rock}){float g=fb(vP.xz*.03+vP.y*.02);a*=.7+.6*g;}
 else if(m==${MAT.metal}){sp=.6;gl=40.;}
 else if(m==${MAT.boards}){float r=floor(uv.y/12.);id=h1(vec2(r,floor(uv.x/46.+h1(vec2(r,1.)))));float e=fract(uv.y/12.)*12.;a*=mix(.62,.84+.26*id,smoothstep(0.,.9,min(e,12.-e)));sp=.16;}
 else if(m==21){a*=1.+.16*step(mod(uv.x,14.),6.);}
 else if(m==22){vec2 q=mod(uv+vec2(mod(floor(uv.y/16.),2.)*8.,0),16.)-8.;a=mix(a,a*1.5+.03,smoothstep(2.4,1.6,length(q)));}
 else if(m==23){k=bump(uv,id,20.,10.);a*=mix(1.22,1.,k);}
 else if(m==24){vec2 q=abs(mod(uv,vec2(34.,60.))-vec2(17.,30.));float e=max(q.x-13.,q.y-25.);a*=1.+.25*smoothstep(1.2,0.,abs(e));}
 else if(m==25){float z=abs(mod(uv.x,18.)-9.);a*=1.+.2*smoothstep(1.5,.5,abs(mod(uv.y+z*.7,15.)-7.));}
 else if(m==26){a*=1.+.16*smoothstep(1.6,.6,abs(mod(uv.x+uv.y,18.)-9.));}
 else if(m==${MAT.icon}){vec4 t=texture(uIc,vec2((mod(vC.r*255.+.5,16.)>=0.?floor(mod(vC.r*255.+.5,16.)):0.)+vC.g,floor((vC.r*255.+.5)/16.)+1.-vC.b)/16.);if(t.a<.4)discard;a=lin(t.rgb);em=a*.25*on;}
 else if(m==${MAT.terrain}){a*=.86+.2*fb(vP.xz*.035)+.12*vn(vP.xz*.5);if(distance(vP.xz,uIsle.xy)>uIsle.z+1.)a=mix(lin(vec3(.36,.27,.36)),lin(vec3(.55,.42,.44)),fb(vP.xy*.02+vP.z*.01))*(.7+.4*vn(vP.xz*.1));}
 if(m==${MAT.leaf}){float g=vn(vP.xy*.22+vP.z*.13)*.6+vn(vP.xz*.5+vP.y*.4)*.4;a*=.62+.72*g;ao*=mix(.62,1.,smoothstep(-.75,.35,n.y));}
 if(uKind==2)a*=mix(vec3(.72),vec3(1.32),vC.a);
 float sn=uLook.x*smoothstep(.55,.85,n.y+.25*fb(vP.xz*.06))*(uKind==3?0.:1.);if(m!=${MAT.earth})a=mix(a,vec3(.82,.87,.98),sn);
 if(uLook.y>0.&&uKind!=3){a*=1.-.35*uLook.y;sp+=.35*uLook.y*max(0.,n.y);gl=50.;}
 float nl=dot(n,uL),sh=shadow(n);float dif=m==${MAT.leaf}?max(0.,nl*.6+.4):max(0.,nl*.86+.14)*step(-.16,nl);
 float cor=1.;vec3 lamp=vec3(0);
 if(uKind==3){float w=vH.x;vec3 q=vI;float c1=smoothstep(0.,20.,min(q.x,w-q.x)),c2=smoothstep(0.,18.,q.y),c3=smoothstep(0.,26.,q.z+84.),c4=smoothstep(0.,16.,104.-q.y);cor=mix(.5,1.,c1)*mix(.62,1.,c2)*mix(.6,1.,c3)*mix(.7,1.,c4);
  float Lw=w/ceil(w/210.);vec3 lp=vec3(Lw*.5-mod(q.x,Lw),86.-q.y,-30.-q.z);lp.x*=.8;float d=length(lp);float at=1./(1.+d*d/3600.);float ld=dot(n,lp/d)*.6+.4;lamp=vec3(1.,.66,.34)*at*max(0.,ld)*on*mix(1.05,2.7,uF.w);}
 ao*=cor;
 vec3 amb=mix(uAmbG,uAmbS,n.y*.5+.5);if(uKind==3)amb=mix(amb*.75,vec3(dot(amb,vec3(.33)))*.8,.4);
 vec3 c=a*(uSun*dif*sh+amb*ao+lamp*ao*ao);
 vec3 H=normalize(uL+V);c+=uSun*sh*sp*pow(max(0.,dot(n,H)),gl)*step(0.,nl);
 float rim=pow(1.-max(0.,dot(n,V)),3.);c+=uAmbS*rim*.35*ao*(uKind==3?.3:1.);
 if(uLook.z>0.){vec2 q=p.xz*.018+p.y*.012;float t=uT*.35;float ca=0.;for(int i=0;i<3;i++){q+=vec2(sin(q.y*1.7+t),cos(q.x*1.9-t*1.1))*.55;ca+=1./(.35+abs(sin(q.x*2.1+t)+cos(q.y*2.3-t)));}c+=a*vec3(.3,.8,.85)*pow(ca*.21,3.)*uLook.z*max(0.,n.y*.7+.3)*mix(.4,1.,sh);}
 if(uSpill.z>0.&&(uKind==1||uKind==2)){float dx=max(0.,max(uSpill.x-p.x,p.x-uSpill.y)),dz=max(0.,p.z),dy=max(0.,p.y);float s=exp(-(dx*dx)/9000.)*exp(-dz/150.)*step(-6.,p.z)*exp(-dy/90.);c+=a*vec3(1.,.6,.28)*s*uSpill.z*max(.25,n.y);}
 float fl=1.;
 if(m==1)em=a*mix(.5,3.6,uF.w)*on+a*.05;
 else if(m==2){float ln=step(.3,fract(uv.y*.28))*step(h1(vec2(floor(uv.y*.28),floor(uT*.4+vR.w))),.55+.4*fract(uv.x*.03));em=a*(.35+.9*ln)*mix(.6,1.5,uF.w)*on;}
 else if(m==3)em=a*(.5+.5*sin(uT*2.6+vP.x*.4+vP.y*.3))*mix(.8,2.4,uF.w)*on;
 else if(m==4){vec3 r=reflect(-V,n);c=mix(c*.35,skyAt(vec3(r.x*.25,abs(r.y)*.2,r.z)),.55);}
 else if(m==6){float d=fract(vL.z*0.+float(vM.z)/16.-uT*1.4);em=a*(.35+2.2*smoothstep(.55,1.,d))*on;}
 else if(m==7)em=vec3(1.,.42,.1)*(1.4+.6*sin(uT*7.+vP.x*.3)*sin(uT*4.3))*2.;
 else if(m==8){em=a*uAll*mix(.9,3.2,uF.w)+skyAt(vec3(0.,.05,-1))*.25*(1.-uAll);c*=.2;}
 c+=em;c+=vec3(1.,.8,.4)*edge*1.6;
 if(uKind==3){if(vR.y>0.){float g=dot(c,vec3(.3,.5,.2));c=mix(c,vec3(g*.35)+uZen*.16,vR.y*.86);}
  if(vR.z!=0.){vec2 q=min(vI.xy,vec2(vH.x-vI.x,104.-vI.y));float e=smoothstep(4.6,3.4,min(q.x,q.y))*smoothstep(-16.,-4.,vI.z);float pu=.75+.25*sin(uT*4.);if(vR.z>0.)c=mix(c,vec3(1.,.72,.2)*1.9*pu,e*vR.z);else{c=mix(c,c*vec3(.9,.42,.42),.5*-vR.z);c=mix(c,vec3(1.,.16,.08)*1.9*pu,e*-vR.z);}}}
 c*=uTint;
 if(uKind!=3)c=fogged(c,p);else c=mix(c,uFog,uF.z*.12);
 o=vec4(c,1);}`;
export const VS_FULL=`#version 300 es
out vec2 uv;void main(){vec2 p=vec2((gl_VertexID<<1)&2,gl_VertexID&2);uv=p;gl_Position=vec4(p*2.-1.,.99999,1);}`;
export const FS_SKY=GLSL_COMMON+`
in vec2 uv;uniform mat4 uIV;uniform vec4 uOrb;/* x,y on screen, size, moon phase */uniform vec3 uOrbC;uniform vec2 uRes;uniform vec4 uLine[8];uniform float uLines;out vec4 o;
void main(){vec4 q=uIV*vec4(uv*2.-1.,1,1);vec3 d=normalize(q.xyz/q.w-uEye);vec3 c=skyAt(d);vec2 s=uv;s.x*=uRes.x/uRes.y;vec2 oc=uOrb.xy;oc.x*=uRes.x/uRes.y;float up=smoothstep(-.01,.05,d.y);
 if(uSky.x>0.){for(int i=0;i<2;i++){vec2 g=s*(i==0?46.:22.)+float(i)*7.;vec2 f=floor(g);float r=h1(f);if(r>.86){vec2 pz=fract(g)-.5-(vec2(h1(f+3.),h1(f+9.))-.5)*.7;float z=length(pz)*(i==0?1.:.55);float tw=.7+.3*sin(uT*(1.+r*3.)+r*90.);c+=vec3(1.,.95,.86)*smoothstep(i==0?.075:.06,0.,z)*tw*uSky.x*up*(i==0?.75:1.6);}}
  float mw=fb(vec2(s.x*1.4+s.y*1.1,s.y*3.-s.x*1.7)*1.6);c+=vec3(.32,.26,.55)*smoothstep(.52,.9,mw)*.22*uSky.x*up;}
 if(uSky.z>0.){float y=uv.y;for(int i=0;i<3;i++){float fi=float(i);float x=s.x*1.6+fi*1.3+sin(y*2.2+uT*.05+fi)*.12;float w=fb(vec2(x*1.1+uT*.018,fi*3.+uT*.012));float b=.5+fi*.11+(w-.5)*.42;float h=y-b;float ray=.55+.45*vn(vec2(x*42.,uT*.35+fi));float a=smoothstep(-.012,.02,h)*exp(-max(0.,h)*7.5)*ray*smoothstep(.28,.62,w);c+=mix(vec3(.08,.95,.55),vec3(.5,.22,.95),clamp(h*4.,0.,1.))*a*.62*uSky.z;}}
 float r=length(s-oc);
 if(uOrb.w<1.5){float disc=smoothstep(uOrb.z,uOrb.z-.003,r);vec2 mc=(s-oc)/uOrb.z;float cr=uF.w>.4?.82+.18*smoothstep(.35,.6,fb(mc*2.2+4.)):1.;c=mix(c,uOrbC*cr,disc);c+=uOrbC*(.16*exp(-r*9.)+.10*exp(-max(0.,r-uOrb.z)*34.));}
 else{vec2 m2=(s-oc)/uOrb.z;float l=length(m2);if(l<1.){vec3 nn=vec3(m2,sqrt(1.-l*l));vec2 g=vec2(atan(nn.x,nn.z)+uT*.01,asin(nn.y));float la=smoothstep(.5,.56,fb(g*2.3+3.)),cl=smoothstep(.52,.72,fb(g*vec2(3.,5.)+uT*.01+9.));vec3 e=mix(vec3(.03,.17,.42),vec3(.12,.34,.12),la);e=mix(e,vec3(.9),cl*.8);float li=max(0.,dot(nn,normalize(vec3(-.6,.5,.62))));e=e*(li*1.5+.02)+vec3(.2,.5,1.)*pow(1.-nn.z,3.)*li*1.6;c=mix(c,e,smoothstep(1.,.985,l));}c+=vec3(.15,.35,.8)*.35*exp(-max(0.,l-1.)*9.)*step(1.,l);}
 if(uLines>0.){float g=0.;for(int i=0;i<7;i++){vec2 A=uLine[i].xy,B=uLine[i].zw;A.x*=uRes.x/uRes.y;B.x*=uRes.x/uRes.y;vec2 pa=s-A,ba=B-A;float t=clamp(dot(pa,ba)/dot(ba,ba),0.,1.);float dl=length(pa-ba*t);if(i<6)g+=smoothstep(.0021,.0008,dl)*.55;float ds=length(pa);g+=.0000170/(ds*ds+.0000085)*(.85+.15*sin(uT*2.+float(i)*2.));}c+=vec3(1.,.9,.66)*min(g,3.)*uLines;}
 o=vec4(c,1);}`;
export const VS_WATER=GLSL_COMMON+`layout(location=0)in vec3 aP;uniform mat4 uVP;uniform vec4 uIsle;uniform float uLevel;out vec3 vP;void main(){vec3 p=vec3(aP.x+uIsle.x,uLevel,aP.z+uIsle.y);vec2 d=p.xz-uIsle.xy;float r=length(d);if(r>uIsle.z)p.xz=uIsle.xy+d/r*uIsle.z;vP=p;gl_Position=uVP*vec4(p,1);}`;
export const FS_WATER=GLSL_COMMON+`in vec3 vP;uniform mat4 uVP;uniform sampler2D uRef;uniform vec3 uWat,uWat2;uniform vec4 uIsle;uniform vec4 uHouse;/* x0,x1,top,depth */uniform float uShore;uniform vec4 uCut;out vec4 o;
void main(){vec2 q=vP.xz;if(distance(q,uIsle.xy)<uIsle.w||vP.z>uCut.x)discard;float dist=length(vP-uEye);float far=smoothstep(600.,5200.,dist-uF.x+600.);
 float t=uT*.55;vec2 g=vec2(0);float a=1.,f=.021;for(int i=0;i<4;i++){g+=a*(vec2(vn(q*f+vec2(t,t*.6)+float(i)*9.)-vn(q*f+vec2(t,t*.6)+float(i)*9.+vec2(.35,0)),vn(q*f*vec2(.7,1.6)-vec2(t*.7,t)+float(i)*5.)-vn(q*f*vec2(.7,1.6)-vec2(t*.7,t)+float(i)*5.+vec2(0,.35))));f*=2.1;a*=.62;}
 vec3 n=normalize(vec3(g.x*.34,1.,g.y*.34)*vec3(1.-far*.6,1.,1.-far*.6));vec3 V=normalize(uEye-vP);vec3 R=reflect(-V,n);R.y=abs(R.y);
 vec3 c=skyAt(vec3(R.x*.5,R.y*.55,R.z));
 if(R.z<-.001){float tt=(uHouse.w-vP.z)/R.z;if(tt>0.){vec3 h=vP+R*tt;vec4 k=uVP*vec4(h,1);vec2 u=k.xy/k.w*.5+.5;float in1=smoothstep(0.,.03,u.x)*smoothstep(1.,.97,u.x)*smoothstep(1.,.9,u.y)*step(0.,u.y);vec3 rc=textureLod(uRef,u,0.).rgb;c=mix(c,rc,in1*.94);}}
 float fr=.06+.94*pow(1.-max(0.,dot(n,V)),4.);vec3 body=mix(uWat,uWat2,exp(-uShore*0.))*(.25+uAmbS*1.1+uSun*.28);c=mix(body,c,clamp(fr+.18,0.,.92));
 float ed=vn(q*.05+uT*.1)*18.;float sd=length(max(abs(q-vec2((uHouse.x+uHouse.y)*.5,0.))-vec2((uHouse.y-uHouse.x)*.5,40.),0.));
 vec3 Hh=normalize(uL+V);c+=uSun*pow(max(0.,dot(n,Hh)),220.)*2.2;
 if(uShore>0.){float w=sd-uShore-ed;float foam=smoothstep(9.,0.,abs(w-6.-6.*sin(uT*.7)))*.6+smoothstep(6.,0.,abs(w-34.-8.*sin(uT*.7+1.3)))*.25;c=mix(c,(uAmbS*1.6+uSun*.8),clamp(foam*vn(q*.16+t)*1.6,0.,.85));}
 o=vec4(fogged(c,vP),.97);}`;
/* Small things in the air. Each is one square whose path is a sum of simple waves, so thousands cost almost nothing. */
export const VS_AIR=GLSL_COMMON+`layout(location=0)in vec2 aQ;layout(location=1)in vec4 iA;/* anchor, seed */layout(location=2)in vec4 iB;/* type, size, spread, speed */uniform mat4 uVP;uniform vec3 uRt,uUp;uniform vec4 uIsle;out vec2 q;out vec4 vK;out vec3 vP;flat out int ty;
void main(){float s=iA.w,sp=iB.w,T=uT*sp;ty=int(iB.x+.5);vec3 p=iA.xyz;float z=iB.y,al=1.,ro=0.;
 if(ty==0){p+=vec3(sin(T*.31+s*40.)*iB.z,sin(T*.47+s*70.)*iB.z*.5,cos(T*.23+s*90.)*iB.z);al=pow(max(0.,sin(T*.9+s*60.)),3.);}
 else if(ty==1||ty==2){float H=iB.z;float y=mod(p.y-T*(18.+s*16.),H);p.y=y;p.x+=sin(T*.6+s*50.)*22.+T*0.;p.z+=cos(T*.5+s*30.)*16.;al=smoothstep(0.,14.,y)*smoothstep(H,H-60.,y);ro=ty==2?T*1.4+s*30.:0.;if(ty==2)z*=.55+.45*abs(sin(T*1.7+s*20.));}
 else if(ty==3){float H=iB.z;float y=mod(p.y+T*(26.+s*24.),H);p.y=y;p.x+=sin(T*1.6+s*40.+y*.04)*6.;al=smoothstep(0.,30.,y)*smoothstep(H,H-80.,y);}
 else if(ty==4){float k=fract(T*.16+s);p+=vec3(k*46.+sin(k*5.+s*9.)*7.,k*150.,0.);z*=.5+k*2.1;al=smoothstep(0.,.12,k)*(1.-k)*.62;}
 else if(ty==5){p+=vec3(sin(T*.05+s*20.)*iB.z,sin(T*.07+s*33.)*iB.z*.4,0.);al=.35+.3*sin(T*.5+s*44.);}
 else if(ty==6){al=1.;}
 else if(ty==7){float k=fract(T*.03+s);p+=vec3(sin(T*.4+s*30.)*30.,k*iB.z,cos(T*.3+s*30.)*24.);al=smoothstep(0.,.04,k)*smoothstep(1.,.75,k);}
 else if(ty==8){float H=iB.z,y=mod(p.y-T*520.,H);p.y=y;p.x-=y*.08;al=.34;}
 else if(ty==9){float a=uT*.45;vec3 d=vec3(cos(a),-.03,sin(a)*.8);float t=(aQ.x+1.)*.5*(aQ.x>0.?1.:1.);p+=d*iB.z*t+vec3(0,1,0)*aQ.y*(5.+t*iB.y);q=vec2(t,aQ.y);vK=vec4(1);vP=p;gl_Position=uVP*vec4(p,1);return;}
 if(ty<8&&ty!=4&&ty!=7&&ty!=6){float r=distance(p.xz,uIsle.xy);al*=smoothstep(uIsle.z+20.,uIsle.z-60.,r);}
 vec2 w=aQ;if(ty==8)w*=vec2(.05,5.);float c=cos(ro),n=sin(ro);w=mat2(c,-n,n,c)*w;vec3 P=p+(uRt*w.x+(ty==8?vec3(0,1,0):uUp)*w.y)*z;q=aQ;vK=vec4(al,s,0,0);vP=P;gl_Position=uVP*vec4(P,1);}`;
export const FS_AIR=GLSL_COMMON+`in vec2 q;in vec4 vK;in vec3 vP;flat in int ty;uniform vec4 uAir;out vec4 o;void main(){float r=length(q),a=0.;vec3 c=vec3(1);
 if(ty==0||ty==6){a=exp(-r*r*5.)*.55+smoothstep(.22,.1,r);c=uAir.rgb*2.2;o=vec4(c*a*vK.x,0.);return;}
 if(ty==1){a=smoothstep(1.,.2,r)*.95;c=uAmbS*2.1+uSun*.6;}
 else if(ty==2){vec2 p=q*vec2(1.,1.7);a=smoothstep(1.,.86,length(p)+.22*abs(q.x));c=uAir.rgb*(uAmbS*1.5+uSun*.7);}
 else if(ty==3){a=(smoothstep(1.,.9,r)*smoothstep(.55,1.,r)*.7+smoothstep(.28,.1,length(q-vec2(-.35,.4))))*.8;c=uAmbS*2.+vec3(.3,.6,.7);}
 else if(ty==4){a=smoothstep(1.,0.,r)*.75;c=uAmbS*1.7+uSun*.55+.05;}
 else if(ty==5){a=smoothstep(1.,.1,r)*.4;c=uAmbS*2.+uSun*.4;}
 else if(ty==7){float b=smoothstep(.62,.5,abs(q.x)*(1.1-.18*q.y))*smoothstep(.95,.86,abs(q.y));o=vec4(vec3(1.,.5,.16)*(b*(1.7-.8*q.y)*1.5+exp(-r*r*2.4)*.24)*vK.x,b*.85*vK.x);return;}
 else if(ty==8){a=smoothstep(1.,.0,abs(q.x))*.5*smoothstep(1.,.5,abs(q.y));c=uAmbS*2.4+.05;}
 else if(ty==9){a=pow(1.-q.x,1.6)*(1.-q.y*q.y);o=vec4(vec3(1.,.86,.55)*a*.75,0.);return;}
 a*=vK.x;o=vec4(c*a,a);}`;
export const FS_DOWN=`#version 300 es
precision highp float;in vec2 uv;uniform sampler2D uA;uniform vec2 uPx;uniform float uFirst;out vec4 o;void main(){vec3 s=vec3(0);for(int y=-1;y<=1;y++)for(int x=-1;x<=1;x++){vec3 c=texture(uA,uv+vec2(x,y)*uPx).rgb;c=min(c,vec3(12.));s+=c*float((2-abs(x))*(2-abs(y)));}o=vec4(s/16.,1);}`;
export const FS_UP=`#version 300 es
precision highp float;in vec2 uv;uniform sampler2D uA,uB;uniform vec2 uPx;uniform float uK;out vec4 o;void main(){vec3 s=vec3(0);for(int y=-1;y<=1;y++)for(int x=-1;x<=1;x++)s+=texture(uA,uv+vec2(x,y)*uPx).rgb*float((2-abs(x))*(2-abs(y)));o=vec4(mix(texture(uB,uv).rgb,s/16.,uK),1);}`;
export const FS_BRIGHT=`#version 300 es
precision highp float;in vec2 uv;uniform sampler2D uA;out vec4 o;void main(){vec3 c=texture(uA,uv).rgb;float l=max(c.r,max(c.g,c.b));o=vec4(c*smoothstep(.85,1.9,l),1);}`;
export const FS_FINAL=`#version 300 es
precision highp float;in vec2 uv;uniform sampler2D uA,uB,uC,uD;uniform highp sampler2D uZ;uniform vec4 uP;/* near, far, focus, blur */uniform vec4 uG;/* bloom, vignette, plan, underwater */uniform vec2 uRes;uniform float uT;uniform vec3 uGrade;out vec4 o;
float dz(vec2 u){float z=texture(uZ,u).r*2.-1.;return 2.*uP.x*uP.y/(uP.y+uP.x-z*(uP.y-uP.x));}
vec3 pbr(vec3 c){float s=.8-.04,d=.15;float x=min(c.r,min(c.g,c.b));float f=x<.08?x-6.25*x*x:.04;c-=f;float p=max(c.r,max(c.g,c.b));if(p<s)return c;float e=1.-s;float n=1.-e*e/(p+e-s);c*=n/p;float g=1.-1./(d*(p-n)+1.);return mix(c,vec3(n),g);}
void main(){vec2 u=uv;if(uG.w>0.)u+=vec2(sin(uv.y*22.+uT*.9),cos(uv.x*19.+uT*.8))*.0011*uG.w;
 float z=dz(u);
 if(uG.z>.01){vec2 e=1.25/uRes;float a=dz(u+vec2(e.x,0)),b=dz(u-vec2(e.x,0)),c=dz(u+vec2(0,e.y)),d=dz(u-vec2(0,e.y));float k=(abs(a+b-2.*z)+abs(c+d-2.*z))/z*900.;vec3 q=texture(uA,u).rgb;vec3 qa=texture(uA,u+vec2(e.x,0)).rgb,qb=texture(uA,u+vec2(0,e.y)).rgb;float ce=length(q-qa)+length(q-qb);float ln=clamp(max(smoothstep(.6,2.4,k),smoothstep(.10,.32,ce)*.8),0.,1.)*step(z,uP.y*.6);vec2 g=abs(fract(uv*uRes/uRes.y*30.)-.5);float gr=smoothstep(.47,.5,max(g.x,g.y))*.09;vec3 bp=mix(vec3(.085,.2,.5),vec3(.86,.92,1.),ln)+gr;o=vec4(bp,1);return;}
 vec3 c=texture(uA,u).rgb;float co=clamp(abs(z-uP.z)/uP.z*uP.w,0.,1.);if(z<uP.y*.7)co=max(co,smoothstep(.36,.5,.5-uv.y)*.35*min(1.,uP.w));else co=0.;vec3 b1=texture(uB,u).rgb,b2=texture(uC,u).rgb;c=mix(c,b1,smoothstep(0.,.45,co));c=mix(c,b2,smoothstep(.45,1.,co));
 c+=texture(uD,u).rgb*uG.x;
 c*=uGrade;vec2 v=uv-.5;c*=1.-dot(v,v)*uG.y;c=pbr(c);c=mix(c*12.92,1.055*pow(max(c,vec3(0)),vec3(1./2.4))-.055,step(.0031308,c));
 float n=fract(sin(dot(gl_FragCoord.xy,vec2(12.9898,78.233)))*43758.5453);o=vec4(c+(n-.5)/160.,1);}`;
