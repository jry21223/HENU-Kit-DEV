// 40 Orange Run effects from Taylor Chen's kit-motion-preview.html, MIT.
// See public/landmarks/LICENSE.txt. Use the campus track's flight coordinates.
export function createEffects(ctx) {
let bag=[],lastEffect,effect,lift=0,sides=3,shapeAge=4,hits=[],until=0;
const radius=12,scroll=100;
const paper = '#f2f0ea', ink = '#161513', muted = '#77716a', orange = '#ff4d00';
    const LETTER_SHAPES = {
      H: ['10001', '10001', '11111', '10001', '10001'],
      E: ['11111', '10000', '11110', '10000', '11111'],
      N: ['10001', '11001', '10101', '10011', '10001'],
      U: ['10001', '10001', '10001', '10001', '11111'],
      K: ['10001', '10010', '11100', '10010', '10001'],
      I: ['11111', '00100', '00100', '00100', '11111'],
      T: ['11111', '00100', '00100', '00100', '00100']
    };
    Object.assign(LETTER_SHAPES, {
      P: ['11110','10001','11110','10000','10000'],
      O: ['01110','10001','10001','10001','01110'],
      C: ['01111','10000','10000','10000','01111']
    });
    const rand = (a, b) => a + Math.floor(Math.random() * (b - a + 1));
    function wordAt(word, x, y, cell, rowHeight = cell) {
      for (let i = 0; i < word.length; i++) {
        if (word[i] === ' ') continue;
        LETTER_SHAPES[word[i]].forEach((row, r) => {
          for (let j = 0; j < row.length; j++) {
            if (row[j] === '1') ctx.fillRect(x + (i*6+j)*cell, y+r*rowHeight, cell+.18, rowHeight+.18);
          }
        });
      }
    }

    function circle(x,y,r) {
      ctx.beginPath();
      ctx.arc(x,y,r,0,2*Math.PI);
    }

    const tau = Math.PI * 2;
    function path(points, fill, stroke) {
      ctx.beginPath();
      for (const [x,y] of points) ctx.lineTo(x,y);
      if (fill) {
        ctx.closePath();
        ctx.fillStyle = fill;
        ctx.fill();
      }
      if (stroke) {
        ctx.strokeStyle = stroke;
        ctx.stroke();
      }
    }

    function disc(x,y,r,color) {
      circle(x,y,r);
      ctx.fillStyle = color;
      ctx.fill();
    }

    // Coordinates are relative to the ball. Each drawing gets its own saved context.
    const animations = {
      // Campus
      graduate(t,p) {
        ctx.translate(0,-11-11*p);
        ctx.rotate(.28*Math.sin(t*tau));
        path([[-13,0],[13,0],[13,9],[0,6],[-13,9]],ink);
        path([[-25,-3],[0,-12],[25,-3],[0,5]],ink);
        const end = 19+7*Math.sin(t*tau);
        path([[0,-4],[19,-1],[end,10]],null,orange);
        path([[end,8],[end-3,18],[end+3,18]],orange);
        disc(0,-4,2.3,orange);
      },
      book(t,p) {
        ctx.translate(0,-17-7*p);
        for (const sign of [-1,1]) {
          ctx.save();
          ctx.scale(sign*(.35+.65*p),1);
          path([[0,6],[25,1],[25,-16],[0,-10]],ink,ink);
          path([[0,4],[23,-1],[23,-19],[0,-13]],paper,ink);
          for (let i=0;i<3;i++) path([[4, -8+i*4],[19,-12+i*4]],null,i?muted:orange);
          ctx.restore();
        }
        const edge=22*Math.cos(t*tau);
        path([[0,4],[edge,-5],[edge,-22],[0,-13]],paper,orange);
      },
      correct(t,p) {
        ctx.translate(0,-28*p);
        ctx.rotate(-.12);
        ctx.fillStyle=paper;
        ctx.fillRect(-15,-16,30,32);
        ctx.strokeStyle=ink;
        ctx.strokeRect(-15,-16,30,32);
        for(let i=0;i<3;i++) {
          const y=i*9-9;
          path([[-2,y],[10,y]],null,muted);
          if(t>.09+i*.14) path([[-12,y],[-9,y+3],[-5,y-3]],null,orange);
        }
        if(t>.5) {
          ctx.lineWidth=3;
          path([[18,-7],[24,0],[37,-16]],null,orange);
        }
      },
      pencil(t) {
        const end=62*t-31;
        ctx.translate(0,-20);
        ctx.beginPath();
        for(let x=-31;x<=end;x++) ctx.lineTo(x,4*Math.sin(x*.31));
        ctx.stroke();
        ctx.translate(end,4*Math.sin(end*.31));
        ctx.rotate(.62+.13*Math.sin(t*tau*3));
        path([[0,0],[-4,-9],[-4,-33],[4,-33],[4,-9]],orange,ink);
        path([[0,0],[-4,-9],[4,-9]],ink);
        ctx.fillStyle=paper;
        ctx.fillRect(-3,-28,6,3);
      },
      plane(t,p) {
        const x=t*112-56, y=-10-21*p;
        ctx.lineWidth=1.4;
        for(let i=1;i<=7;i++) {
          const a=t-i*.07;
          if(a<0) break;
          const d=a*112-56, h=-10-21*Math.sin(Math.PI*a);
          path([[d,h],[d+3,h-1]],null,muted);
        }
        ctx.translate(x,y);
        ctx.rotate(.65*(2*t-1));
        path([[-16,-10],[19,-5],[-11,13],[-6,1]],paper,ink);
        path([[19,-5],[-6,1],[-11,13]],orange);
        path([[19,-5],[-6,1],[-16,-10]],null,ink);
      },
      // Weather and festival motifs
      rainbow(t) {
        ctx.lineWidth=4;
        for(let i=0;i<3;i++) {
          ctx.strokeStyle=[ink,orange,muted][i];
          ctx.beginPath();
          ctx.arc(0,1,38-6*i,Math.PI,Math.PI*(1+Math.min(1,2.4*t)));
          ctx.stroke();
        }
        for(const s of [-1,1]) {
          const x=s*34;
          for(const dx of [-8,0,8]) disc(x+dx,dx?0:-4,dx?5:7,ink);
          ctx.fillStyle=ink;
          ctx.fillRect(x-9,0,18,5);
        }
      },
      umbrella(t) {
        for(let i=0;i<10;i++) {
          const x=(i-4.5)*10;
          const y=-49+((t*2.1+i*.39)%1)*(Math.abs(x)<30?13:51);
          path([[x,y],[x-2,y+5]],null,muted);
        }
        ctx.rotate(.14*Math.sin(t*tau));
        path([[0,-39],[0,-8]],null,ink);
        path([[-28,-16],[-22,-27],[-12,-33],[0,-36],[12,-33],[22,-27],[28,-16],
              [18,-20],[9,-16],[0,-20],[-9,-16],[-18,-20]],orange,ink);
        path([[-9,-16],[-6,-30],[0,-36],[6,-30],[9,-16]],null,ink);
      },
      snow(t,p) {
        ctx.rotate(t*Math.PI);
        for(let i=0;i<6;i++) {
          ctx.rotate(tau/6);
          const r=15+17*p;
          path([[9,0],[r,0]],null,ink);
          for(let j=0;j<2;j++) {
            const d=r-3-j*8;
            path([[d+4,-6],[d,0],[d+4,6]],null,j?orange:ink);
          }
          disc(r+6,0,2,orange);
        }
      },
      lantern(t) {
        ctx.rotate(.22*Math.sin(t*tau));
        path([[0,-40],[0,-18]],null,ink);
        disc(0,0,19,orange);
        ctx.save();
        ctx.scale(.65,1);
        circle(0,0,19);ctx.strokeStyle=ink;ctx.stroke();
        ctx.restore();
        ctx.fillStyle=ink;
        ctx.fillRect(-10,-20,20,5);
        ctx.fillRect(-10,15,20,5);
        for(let i=-2;i<=2;i++) {
          path([[i*2,20],[i*3+5*Math.sin(t*tau),33-Math.abs(i)]],null,orange);
        }
      },
      fish(t) {
        ctx.rotate(-.6+1.2*t);
        const tail=9*Math.sin(t*tau*3);
        path([[-15,0],[-37,tail-12],[-31,tail],[-37,tail+12]],orange,ink);
        path([[-14,-8],[0,-21],[6,-9]],ink);
        path([[-23,0],[-10,-11],[8,-12],[21,-5],[24,1],[13,10],[-6,11]],orange,ink);
        disc(14,-3,3,paper);
        disc(15,-3,1.6,ink);
        for(let i=0;i<3;i++) {
          circle(30+i*7,-5-i*8-6*t,2+i);ctx.strokeStyle=muted;ctx.lineWidth=1.4;ctx.stroke();
        }
      },
      // Creatures
      cat(t) {
        ctx.rotate(.14*Math.sin(t*tau));
        for(const s of [-1,1]) {
          const ear=-21-3*Math.sin(t*tau*s);
          path([[s*3,-7],[s*15,ear],[s*13,-3]],ink,ink);
          path([[s*8,-8],[s*13,ear+5],[s*12,-6]],orange);
          for(let i=-1;i<=1;i++) path([[s*12,2+i*3],[s*26,2+i*7]],null,ink);
        }
      },
      bunny(t,p) {
        for(const s of [-1,1]) {
          ctx.save();
          ctx.translate(s*5,-6);
          ctx.rotate(s*(.25+.26*Math.sin(t*tau*2)));
          ctx.scale(1,.6+.4*p);
          path([[-4,0],[-6,-23],[-3,-33],[1,-36],[5,-31],[6,-21],[4,0]],paper,ink);
          ctx.fillStyle=orange;
          ctx.fillRect(-2,-27,4,22);
          ctx.restore();
          disc(s*12,5,3.5,orange);
        }
      },
      ghost(t,p) {
        const sway=4*Math.sin(t*tau*2);
        ctx.translate(sway,-26*p);
        ctx.beginPath();
        ctx.arc(0,-5,15,Math.PI,tau);
        for(let i=0;i<7;i++) ctx.lineTo(15-5*i+sway,10+5*(i%2));
        ctx.closePath();
        ctx.fillStyle=ink;ctx.fill();
        for(const s of [-1,1]) {
          disc(s*6,-6,3,paper);
          disc(s*6+1,-5,1.6,orange);
        }
      },
      butterfly(t) {
        for(const s of [-1,1]) {
          ctx.save();
          ctx.scale(s*(.67+.33*Math.sin(4*t*tau)),1);
          path([[0,0],[18,-22],[34,-25],[38,-17],[33,-4],[17,3]],orange,ink);
          path([[0,1],[22,0],[30,11],[21,17],[13,15]],ink,ink);
          disc(27,-13,5,ink);
          disc(20,8,3,orange);
          ctx.restore();
          path([[s*3,-8],[s*8,-22]],null,ink);
          disc(s*8,-22,2,ink);
        }
      },
      // Inventions and toys
      balloon(t) {
        ctx.rotate(.13*Math.sin(t*tau));
        for(const s of [-1,1]) path([[s*7,-5],[s*15,-26]],null,ink);
        path([[-6,-18],[-17,-32],[-16,-44],[-9,-51],[0,-53],[9,-51],[16,-44],
              [17,-32],[6,-18]],orange,ink);
        path([[-2,-18],[-7,-36],[-5,-47],[0,-53],[5,-47],[7,-36],[2,-18]],paper);
        ctx.fillStyle=ink;ctx.fillRect(-7,-20,14,5);
      },
      ufo(t,p) {
        const x=Math.sin(t*tau)*16;
        ctx.globalAlpha *= .25;
        path([[x-7,-30],[x+7,-30],[21,10],[-21,10]],orange);
        ctx.globalAlpha = Math.min(1,3*p);
        ctx.translate(x,-35+3*Math.sin(t*tau*2));
        disc(0,-3,11,paper);ctx.strokeStyle=ink;ctx.stroke();
        path([[-25,1],[-13,-5],[13,-5],[25,1],[16,6],[-16,6]],ink);
        for(let i=-2;i<=2;i++) disc(i*8,1,2,(Math.floor(t*12)+i)%2?orange:paper);
      },
      magnet(t) {
        ctx.lineWidth=8;
        ctx.beginPath();
        ctx.arc(0,0,21,0,Math.PI);
        ctx.lineTo(-21,-13);ctx.stroke();
        path([[21,0],[21,-13]],null,orange);
        for(const s of [-1,1]) {
          ctx.fillStyle=ink;ctx.fillRect(s*21-4,-20,8,8);
          for(let i=0;i<3;i++) {
            const a=(i/3+t*2)%1;
            ctx.fillRect(s*(21+12*(1-a)*Math.sin(6*i+t*4))-2,-45+a*21,4,5);
          }
        }
      },
      pinwheel(t) {
        path([[0,-7],[0,-26]],null,ink);
        ctx.translate(0,-30);
        ctx.rotate(t*tau*1.5);
        for(let i=0;i<4;i++) {
          ctx.rotate(Math.PI/2);
          path([[0,0],[0,-20],[15,-20]],i%2?orange:ink);
          path([[0,0],[0,-20],[-6,-8]],i%2?ink:orange);
        }
        disc(0,0,3,paper);
      },
      hourglass(t) {
        ctx.translate(0,-29);
        ctx.rotate(Math.PI*Math.min(1,t*4));
        const a=Math.max(0,(t-.25)/.75);
        path([[-12,17],[12,17],[0,0],[12,-17],[-12,-17],[0,0]],paper,ink);
        path([[-9*(1-a),14*(1-a)],[9*(1-a),14*(1-a)],[0,0]],orange);
        path([[-10,-15],[0,-15+12*a],[10,-15]],orange);
        ctx.fillStyle=orange;ctx.fillRect(-.8,-15+12*a,1.6,15-12*a);
        ctx.fillStyle=ink;
        ctx.fillRect(-15,-20,30,4);ctx.fillRect(-15,16,30,4);
      },
      gift(t,p) {
        const y=7+11*p;
        ctx.fillStyle=ink;
        ctx.fillRect(-18,y,36,16);
        ctx.fillStyle=orange;
        ctx.fillRect(-3,y,6,16);
        ctx.translate(-13*p,-9-18*p);
        ctx.rotate(-.5*p);
        ctx.fillStyle=orange;
        ctx.fillRect(-21,-4,42,8);
        path([[0,-4],[-12,-9],[-10,-16],[0,-4],[10,-16],[12,-9]],null,ink);
        ctx.fillStyle=ink;ctx.fillRect(-3,-4,6,8);
      },
      rocket(t,p) {
        ctx.rotate(.2 + .8*t);
        const fire = (14 + 5*Math.sin(t*46))*p;
        path([[-5,12],[0,12+fire],[5,12]], orange);
        path([[-2,12],[0,12+fire*.55],[2,12]], paper);
        for (const side of [-1,1]) {
          path([[side*8,0],[side*16,9],[side*16,16],[side*6,11]],ink);
        }
        path([[-9,12],[-10,-5],[-7,-15],[0,-24],[7,-15],[10,-5],[9,12]],paper,ink);
        path([[-7,-15],[0,-24],[7,-15]],orange);
      },
      wings(t,p) {
        for (const side of [-1,1]) {
          ctx.save();
          ctx.scale(side,1);
          ctx.rotate(-.16 + .34*Math.cos(t*tau*3));
          for (let i=0;i<3;i++) {
            const y = i*6-7, end = 16 + (25-6*i)*p;
            path([[7,y],[end,y-7],[end-5,y],[7,y+5]], i===1?orange:ink);
          }
          ctx.restore();
        }
      },
      twins(t,p) {
        for (const side of [-1,1]) {
          const x = side*35*p, y = side*12*Math.sin(t*tau)*p;
          path([[0,0],[x,y]],null,muted);
          disc(x,y,8,side===1?ink:orange);
          disc(x,y,4.5,paper);
        }
      },
      lightning(t,p) {
        const beat = Math.floor(t*13);
        ctx.lineJoin = 'round';
        for (const side of [-1,1]) {
          const points = [[side*8,0]];
          for (let i=1;i<=8;i++) {
            const y = 12*Math.sin(beat*2+side*i*13.5)*p;
            points.push([side*(8+7*i*p),y]);
          }
          ctx.lineWidth = 4;
          path(points,null,ink);
          ctx.lineWidth = 1.8;
          path(points,null,orange);
        }
      },
      heart(t,p) {
        const rows = ['0110110','1111111','1111111','0111110','0011100','0001000'];
        for (let i=0;i<5;i++) {
          const x = (i-2)*19*p, y = -(i%2?21:30)*p + 4*Math.sin(t*tau*2+i);
          const size = i===2?3:1.65;
          ctx.fillStyle = i%2?ink:orange;
          rows.forEach((row,r) => {
            for (let j=0;j<7;j++) if (row[j]==='1') {
              ctx.fillRect(x+(j-3.5)*size,y+(r-3)*size,size+.1,size+.1);
            }
          });
        }
      },
      planet(t,p) {
        ctx.rotate(-.45);
        ctx.scale(1,.32);
        ctx.lineWidth = 3;
        circle(0,0,17+13*p);
        ctx.strokeStyle = ink;
        ctx.stroke();
        circle(0,0,23+14*p);
        ctx.strokeStyle = orange;
        ctx.stroke();
        ctx.translate((23+14*p)*Math.cos(t*tau),(23+14*p)*Math.sin(t*tau));
        ctx.scale(1,1/.32);
        disc(0,0,3.5,orange);
      },
      melody(t,p) {
        for (let i=0;i<5;i++) {
          const phase = (t*1.4+i*.2)%1;
          const x = (i-2)*18*p, y = -34*phase + 4*Math.cos(i+t*tau);
          ctx.globalAlpha = p*Math.sin(Math.PI*phase);
          const color = i%2?ink:orange;
          disc(x,y,4,color);
          path([[x+3,y],[x+3,y-13],[x+9,y-10]],null,color);
        }
      },
      spring(t,p) {
        const base = Math.min(radius+lift,12+42*p);
        const points = [[0,8]];
        for (let i=0;i<12;i++) points.push([(i%2?1:-1)*9*p,10+(base-12)*i/11]);
        points.push([0,base]);
        ctx.lineJoin = 'round';
        path(points,null,ink);
        ctx.fillStyle = orange;
        ctx.fillRect(-14,base-3,28,3);
      },
      bloom(t,p) {
        ctx.rotate(t*Math.PI);
        for (let i=0;i<8;i++) {
          ctx.rotate(tau/8);
          const r = 7*p;
          disc(11+r,0,r,i%2?paper:orange);
          ctx.strokeStyle = i%2?ink:orange;
          ctx.lineWidth = 1.5;
          ctx.stroke();
        }
      },
      chute(t,p) {
        ctx.rotate(Math.sin(t*tau)*.18);
        const open = Math.min(1,p*1.8);
        ctx.scale(open,open);
        for (const x of [-27,-9,9,27]) path([[0,0],[x,-23]],null,ink);
        ctx.beginPath();
        ctx.arc(0,-23,27,Math.PI,tau);
        ctx.fillStyle = orange;
        ctx.fill();
        ctx.save();
        ctx.scale(.38,1);
        ctx.beginPath();
        ctx.arc(0,-23,27,Math.PI,tau);
        ctx.fillStyle = ink;
        ctx.fill();
        ctx.restore();
        path([[-27,-23],[27,-23]],null,ink);
      },
      focus(t,p) {
        const d = 34 - 16*p;
        for (let i=0;i<4;i++) {
          ctx.rotate(Math.PI/2);
          path([[-d,-d+10],[-d,-d],[-d+10,-d]],null,ink);
        }
        ctx.fillStyle = orange;
        ctx.fillRect(-d-4, (2*t-1)*d, 2*d+8, 2);
        disc(d-3,-d+3,2.5,orange);
      },
      comet(t,p) {
        ctx.rotate((t-.5)*1.7);
        for (let i=0;i<5;i++) {
          const y = (i-2)*4;
          const length = (72-15*Math.abs(i-2)+Math.sin(t*26+i)*8)*p;
          path([[-4,y-3],[-length,y+Math.sin(t*15+i)*4],[-4,y+3]],i%2?ink:orange);
        }
        for (let i=0;i<8;i++) {
          const f = (i*.125+t*2)%1;
          ctx.fillStyle = i%2?ink:orange;
          ctx.fillRect(-f*83*p,Math.cos(i*4)*13,3,3);
        }
      },
      crown(t,p) {
        ctx.translate(0,-11-5*p);
        ctx.rotate(.16*Math.sin(t*tau));
        path([[-13,0],[-17,-16],[-7,-9],[0,-21],[7,-9],[17,-16],[13,0]],orange,ink);
        ctx.fillStyle = ink;
        ctx.fillRect(-13,2,26,3);
        for (const x of [-17,0,17]) disc(x,x===0?-21:-16,2.5,ink);
        path([[-3,-6],[0,-10],[3,-6],[0,-2]],paper);
      },
      kit(t,p) {
        ctx.translate(0,-27*p);
        ctx.rotate((1-p)*-.35);
        ctx.fillStyle = ink;
        ctx.fillRect(-36,-13,72,26);
        ctx.fillStyle = orange;
        path([[-29,6],[-23,-6],[-17,6]],orange);
        ctx.fillStyle = paper;
        wordAt('KIT',-10,-5,2.3,2);
        path([[-5,13],[0,18],[5,13]],ink);
      }
    };

    function extras(t) {
      const pulse = Math.sin(Math.PI*t);
      ctx.save();
      ctx.fillStyle = ctx.strokeStyle = orange;
      ctx.lineWidth = 2;
      if (animations[effect]) {
        ctx.globalAlpha = Math.min(1, pulse*3);
        ctx.lineJoin = 'round';
        // Fold attachments away as the ball leaves or meets a surface.
        const spread = Math.min(1, pulse*3.4);
        ctx.scale(spread,spread);
        animations[effect](t,pulse);
      } else if (effect === 'trail') {
        for (let i=1; i<=3; i++) {
          ctx.globalAlpha = (.9 - i*.2)*pulse;
          circle(-i*10,i*8*(1-2*t),9-i);
          ctx.stroke();
        }
      } else if (effect === 'slow') {
        ctx.globalAlpha = .8*(1-t);
        circle(0,0,10+28*t);
        ctx.stroke();
        ctx.fillRect(-1,-6,2,6);
        ctx.fillRect(-1,0,6,2);
      } else if (effect === 'orbit' || effect === 'star') {
        const n = effect === 'orbit' ? 2 : 8;
        ctx.rotate(t * Math.PI * 2);
        for (let i=0; i<n; i++) {
          ctx.rotate(2 * Math.PI/n);
          const x = 10 + pulse*(n===2?16:10);
          ctx.globalAlpha = pulse;
          if (n === 2) {
            circle(x,0,3);
            ctx.fill();
          } else ctx.fillRect(x,-1.3, i%2===0?9:4,2.6);
        }
      } else if (effect === 'wave') {
        for (let i=0; i<3; i++) {
          const p = (2*t + i/3) % 1;
          ctx.globalAlpha = pulse*(1-p);
          ctx.strokeRect(-10-26*p,-10-26*p,20+52*p,20+52*p);
        }
      }
      ctx.restore();
    }

    
const catalog=[...Object.keys(animations),'shape','trail','slow','orbit','star','wave'];
function randomEffect() {
      if (!bag.length) bag = catalog.slice();
      const options = bag.length > 1 ? bag.filter(key => key !== lastEffect) : bag;
      const picked = options[rand(0, options.length-1)];
      bag.splice(bag.indexOf(picked), 1);
      return picked;
    }

    
function activate(now){
 if(effect)return;
 hits=hits.filter(t=>now-t<=30000);
 hits.push(now);
 if(hits.length===7){hits=[];until=now+2400}
 effect=lastEffect=randomEffect();
 if(effect==='shape'){
   const options=[3,4,5,6,7,8].filter(n=>n!==sides);
   sides=options[rand(0,options.length-1)];
   shapeAge=0;
 }else shapeAge=4;
}
function drawBall(t,height,duration,age){
 if(!effect&&shapeAge>=4)return false;
 lift=height;
 const flight=age;
 ctx.save();
if (effect) extras(t);
      const morph = Math.min(1, shapeAge/.16, (4-shapeAge)/.55);
      const r = radius - 1.25;
      if (morph > 0) {
        const step = 2*Math.PI/sides;
        const edges = Math.max(1, Math.round(duration*scroll*sides/65));
        const turn = Math.min(1,Math.max(0,(t-.025)/.95)) * edges * step;
        const points = [];
        let bottom = 0;
        for (let i=0; i<sides; i++) {
          const a = turn + (i-.5)*step;
          const divisions = morph === 1 ? 1 : 16;
          for (let j=0; j<divisions; j++) {
            const u = j/divisions;
            const x = -(1-u)*Math.sin(a) - u*Math.sin(a+step);
            const y = (1-u)*Math.cos(a) + u*Math.cos(a+step);
            const d = r*(morph+(1-morph)/Math.hypot(x,y));
            points.push([x*d, y*d]);
            bottom = Math.max(bottom, y*d);
          }
        }
        ctx.translate(0,(r-bottom)*Math.max(0,1-lift/10));
        ctx.beginPath();
        for (const [x,y] of points) ctx.lineTo(x,y);
        ctx.closePath();
      } else {
        if (effect === 'trail') {
          const squash = Math.max(0, 1-flight/.1)*.25;
          ctx.translate(0, radius*squash);
          ctx.scale(1+squash,1-squash);
        }
        circle(0,0,r);
      }
      ctx.fillStyle = paper;
      ctx.fill();
      ctx.strokeStyle = effect || morph>0 ? orange : muted;
      ctx.lineWidth = 2.5;
      ctx.lineJoin = 'round';
      ctx.stroke();
      if (effect === 'cat' || effect === 'bunny') {
        ctx.globalAlpha = Math.min(1,3*Math.sin(t*Math.PI));
        for (const sign of [-1,1]) disc(sign*3.6,-1.5,1.5,ink);
        path([[-2,2],[2,2],[0,4]],orange);
      }
      if (effect === 'slow') {
        ctx.fillStyle = ink;
        ctx.fillRect(-1,-6,2,7);
        ctx.fillRect(0,-1,5,2);
      }
      ctx.restore();
    
return true;
}
function celebrate(width,now){
 const celebration=(until-now)/1000;
if (celebration > 0) {
        const t = 2.4-celebration;
        ctx.globalAlpha = Math.min(1,t*6,celebration*3);
        const unit = Math.min(4, width/56);
        ctx.fillStyle = ink;
        wordAt('HENU KIT', (width-47*unit)/2,22,unit);
        for (let i=0; i<34; i++) {
          const x = ((i*17.5 + 1) % 34)*width/34;
          const y = (t*80 + i*49)%145;
          ctx.fillStyle = i%3 ? orange : ink;
          if (y<15 || y>48) ctx.fillRect(x,y,3,5);
        }
        ctx.globalAlpha = 1;
      }

}
return {activate,drawBall,celebrate,step(dt,landed){
 if(landed)effect=null;
 shapeAge+=dt;
 return effect==='slow'?dt*.55:dt;
}};
}
