// Adapted from Taylor Chen's henu-campus-preview.html (MIT, public/landmarks/LICENSE.txt).
// Preserve the original contact points, flight planner, camera and fruit morph.
import { createEffects } from "./kit-motion";
export function startTrack(canvas) {
  const ctx = canvas.getContext("2d");
  if (!ctx) return;
  const effects = createEffects(ctx);
  const orange = "#ff4d00",
    paper = "#f2f0ea",
    ink = "#161513";
  const buildings = [
    ["preparatory_school", "留学欧美预备学校", 80, 54.4, 35, 4, 12, 0.46, 27.2],
    ["south_gate", "明伦校区南门", 80, 51.2, 48.6, 29, 51, 1.07, 38],
    ["youlan_hall", "郑州校区友兰学堂", 96, 47.1, 45, 40, 55, 1.31, 30.5],
    ["auditorium", "河南大学大礼堂", 104, 46, 45.4, 48, 56, 0.45, 25],
  ];
  const campus = [],
    pieces = [],
    flights = [],
    radius = 12,
    gravity = 720;
  const cruise = 100,
    minRise = 3 * radius,
    maxPeak = 89,
    flatMax = minRise + 3;
  const launch = (h) => Math.sqrt(2 * gravity * h);
  const range = (from, to, peak) =>
    (cruise * (launch(peak - from) + launch(peak - to))) / gravity;
  const minStride = range(0, 0, minRise),
    maxStride = range(0, 0, flatMax);
  const tau = 0.032,
    restitution = 0.46,
    loadTime = 0.09;
  const random = (lo, hi) => lo + Math.random() * (hi - lo);

  let period = 0,
    trackLength = 0,
    time = 0,
    lastTime = 0,
    fruitStart = 0;
  function follow([first, second], speed, dt) {
    const t = dt / tau,
      decay = Math.exp(-t);
    return [
      speed + (first - speed) * decay,
      speed + (second - speed + (first - speed) * t) * decay,
    ];
  }
  function pose(f, elapsed) {
    const age = Math.max(0, elapsed - f.hold),
      t = age / f.duration;
    let camera = follow(f.camera, 0, Math.min(f.hold, elapsed)),
      travel = 0;
    const sideAge = f.wall ? age - f.wall : -1;
    if (f.wall) {
      const forward = Math.min(age, f.wall),
        back = Math.max(0, sideAge);
      travel = f.speed * forward - f.backSpeed * back;
      camera = follow(follow(camera, f.speed, forward), -f.backSpeed, back);
    } else if (f.fraction < 1) {
      for (let before = 0; before < age;) {
        const end = Math.min(before + 1 / 120, age);
        const u = Math.max(0, (end - f.clearance) / (f.duration - f.clearance));
        const x =
          f.speed *
          (f.fraction * end + (1 - f.fraction) * f.duration * u * u * (2 - u));
        camera = follow(camera, (x - travel) / (end - before), end - before);
        travel = x;
        before = end;
      }
    } else {
      travel = f.speed * age;
      camera = follow(camera, f.speed, age);
    }
    return {
      camera,
      travel,
      age,
      t,
      sideAge,
      lead: tau * (200 - camera[0] - camera[1]),
    };
  }
  function jump(
    distance,
    from,
    to,
    hold = 0,
    gap = Infinity,
    wall = 0,
    backSpeed = 0,
  ) {
    const duration = distance / cruise,
      up = (to - from) / duration + (gravity * duration) / 2;
    const previous = flights.at(-1);
    const impact =
      ((previous?.impact ?? 0) + 1 + Math.floor(Math.random() * 4)) % 5;
    const clearance =
      (up - Math.sqrt(Math.max(0, up * up + 2 * gravity * (from - to)))) /
      gravity;
    const fraction =
      clearance > 0 ? Math.min(1, gap / (cruise * clearance)) : 1;
    const f = {
      start: period,
      x: trackLength,
      from,
      up,
      duration,
      speed: cruise,
      wall,
      backSpeed,
      hold,
      impact,
      clearance,
      fraction,
      camera: previous?.endCamera ?? [cruise, cruise],
    };
    const end = pose(f, duration + hold);
    f.endCamera = end.camera;
    flights.push(f);
    period += duration + hold;
    trackLength += end.travel;
  }

  function contacts(piece) {
    const { w, word, left, right, id, cell } = piece;
    if (word) {
      const pixels = [];
      for (let j = 0; j < word.length; j++)
        for (let k = 0; k < 5; k++)
          if (letters[word[j]] & (1 << (24 - k)))
            pixels.push((6 * j + k + 0.5) * cell);
      const nearest = (x) =>
        pixels.reduce((a, b) => (Math.abs(a - x) < Math.abs(b - x) ? a : b));
      if (cell < 5) {
        const first = Math.random() < 0.5 ? 11.25 : 21.25,
          middle = nearest(first + 69);
        return [first, middle, nearest(middle + 71)];
      }
      if (word === "KIT") return [32.5 + 5 * Math.floor(random(0, 3))];
      const first = Math.random() < 0.5 ? 22.5 : 32.5,
        last = nearest(first + 72);
      return [first, last - first < minStride ? w - cell / 2 : last];
    }
    if (!piece.img) return [random(4, Math.min(w - 4, 26))];
    const first = random(left, right);
    return id === 0
      ? [first, random(Math.max(w - right, first + minStride), w - left)]
      : [first];
  }
  // Store one lap of random impulses and contacts so pausing and scrubbing never
  // reroll a landing. Only the next lap draws a new set of roof positions.
  function plan(target = null) {
    pieces.length = flights.length = 0;
    trackLength = period = 0;
    const gaps = [1, 1, 1, 2, 2, 2, 2, 2, 2, 3, 3, 3, 3, 4, 4];
    const words = [
      "HENU",
      "KIT",
      "HENU",
      "KIT",
      "KEEP IN TOUCH",
      "HENU",
      "KIT",
      "HENU",
      "KIT",
    ];
    let building = Math.floor(random(0, 4));
    for (let i = 0; i < 15; i++) {
      const count = gaps.splice(
        i ? Math.floor(random(0, gaps.length)) : gaps.length - 1,
        1,
      )[0];
      for (let j = 0; j < count; j++)
        pieces.push({
          w: Math.floor(random(20, 61)),
          roof: Math.floor(random(8, 35)),
        });
      if (i % 5 === 1 || i % 5 === 3)
        pieces.push({ ...campus[building++ % 4] });
      else {
        const word = words.shift(),
          cell = word.includes(" ") ? 2.5 : 5;
        pieces.push({
          word,
          cell,
          w: (6 * word.length - 1) * cell,
          roof: cell === 5 ? 25 : 15,
          eaveX: 0,
          eaveY: 22,
        });
      }
    }
    const miss =
      target === null ? null : pieces.find((p) => (p.word ?? p.id) === target);
    let exit = 0;
    for (const [index, piece] of pieces.entries()) {
      const { w, roof, id, cell } = piece,
        feet = (piece.feet = contacts(piece));
      const peak =
        piece.img && id !== 0
          ? random(maxPeak - 3, maxPeak)
          : Math.max(minRise, roof + random(19, 29));
      const hit = miss
        ? piece === miss
        : (piece.img || cell === 5) && Math.random() < 1 / 9;
      const wall = hit
        ? (launch(minRise) - launch(minRise + radius - piece.eaveY)) / gravity
        : 0;
      const approach = hit
        ? radius + cruise * wall - piece.eaveX
        : Math.max(28, range(0, roof, peak) - feet[0]);
      const base = exit + approach;
      const hops = index
        ? Math.floor(
            random(
              Math.ceil((180 - base) / minStride),
              Math.floor((320 - base) / maxStride) + 1,
            ),
          )
        : 2;
      for (let j = 0; j < hops; j++) jump(random(minStride, maxStride), 0, 0);
      piece.x = trackLength + approach;
      if (hit) {
        const remaining = minStride / cruise - wall,
          foot = radius - piece.eaveX + feet[0];
        const min = range(0, roof, Math.max(minRise, roof + 4)) - foot,
          max = range(0, roof, maxPeak) - foot;
        const backSpeed =
          Math.max(min, Math.min(max, cruise * restitution * remaining)) /
          remaining;
        jump(minStride, 0, 0, 0, Infinity, wall, backSpeed);
      }
      for (const [step, foot] of feet.entries()) {
        jump(
          piece.x + foot - trackLength,
          step ? roof : 0,
          roof,
          hit && !step ? loadTime : 0,
          piece.x - trackLength - radius,
        );
        if (!step) piece.touchdown = period;
      }
      const edge = w - feet.at(-1) + radius + 1;
      const rise = Math.max(
        (gravity / 2) * (edge / (2 * cruise)) ** 2,
        random(minRise, minRise + 5),
      );
      jump(range(roof, 0, Math.min(maxPeak, roof + rise)), roof, 0);
      exit = trackLength - piece.x - w;
    }
    fruitStart = Math.floor(random(3, flights.length - 7));
  }
  for (const [
    index,
    [file, name, w, h, roof, left, right, eaveX, eaveY],
  ] of buildings.entries()) {
    const img = new Image();
    img.alt = name;
    campus.push({ id: index, w, h, img, roof, left, right, eaveX, eaveY });
    img.onload = () => draw();
    img.src = "/landmarks/" + file + ".svg";
  }
  const letters = {
    H: 0b10001_10001_11111_10001_10001,
    E: 0b11111_10000_11110_10000_11111,
    N: 0b10001_11001_10101_10011_10001,
    U: 0b10001_10001_10001_10001_11111,
    P: 0b11110_10001_11110_10000_10000,
    O: 0b01110_10001_10001_10001_01110,
    C: 0b01111_10000_10000_10000_01111,
    K: 0b10001_10010_11100_10010_10001,
    I: 0b11111_00100_00100_00100_11111,
    T: 0b11111_00100_00100_00100_00100,
  };
  function word(text, left, cell, height) {
    ctx.fillStyle = ink;
    const row = height / 5;
    for (let i = 0; i < text.length; i++)
      for (let k = 0; k < 25; k++) {
        if (letters[text[i]] & (1 << (24 - k)))
          ctx.fillRect(
            left + cell * (6 * i + (k % 5)),
            -height + row * Math.floor(k / 5),
            cell + 0.1,
            row + 0.1,
          );
      }
  }
  function disc(x, y, r, color) {
    ctx.fillStyle = color;
    ctx.beginPath();
    ctx.arc(x, y, r, 0, Math.PI * 2);
    ctx.fill();
  }
  function ball(fruit, t) {
    ctx.save();
    if (fruit < 1) {
      disc(0, 0, radius - 1.25, paper);
      ctx.lineWidth = 2.5;
      ctx.strokeStyle = "#6e6964";
      ctx.stroke();
    }
    if (fruit > 0) {
      ctx.globalAlpha = fruit;
      ctx.rotate(0.23 * Math.sin(t * Math.PI * 2));
      disc(0, 0, 12, "#ff8a00");
      ctx.strokeStyle = paper;
      ctx.lineWidth = 1.5;
      ctx.beginPath();
      ctx.arc(0, 0, 8, 3.42, 4.2);
      ctx.stroke();
      ctx.translate(0, -11);
      ctx.scale(fruit, fruit);
      ctx.fillStyle = ink;
      ctx.beginPath();
      ctx.moveTo(-0.5, 0);
      ctx.bezierCurveTo(0.5, -6, 6, -7, 10, -5);
      ctx.bezierCurveTo(8, 0, 4, 1, -0.5, 0);
      ctx.fill();
      ctx.lineWidth = 0.7;
      ctx.beginPath();
      ctx.moveTo(1, -1);
      ctx.lineTo(6, -4);
      ctx.stroke();
    }
    ctx.restore();
  }
  function splash(age, travel, floor, mode) {
    const t = age / 0.32;
    if (t >= 1) return;
    ctx.save();
    ctx.translate(-travel, -floor);
    ctx.globalAlpha = 1 - t;
    ctx.lineWidth = 1.2;
    ctx.strokeStyle = orange;
    if (mode === 0 || mode === 2) {
      ctx.beginPath();
      ctx.ellipse(0, 0, 6 + 21 * t, 1.5 + 2 * t, 0, 0, Math.PI * 2);
      ctx.stroke();
      if (mode === 2) {
        ctx.beginPath();
        ctx.ellipse(0, 0, 4 + 12 * t, 1 + t, 0, 0, Math.PI * 2);
        ctx.stroke();
      }
    }
    for (let i = 0; i < 6; i++) {
      const sign = i % 2 ? 1 : -1;
      const x = sign * (7 + (18 + 4 * i) * t),
        y = -2 - (34 + (i % 3) * 16) * t * (1 - t);
      ctx.fillStyle = orange;
      if (mode === 0) disc(x, y, 1.5, orange);
      if (mode === 1) {
        ctx.beginPath();
        ctx.moveTo(x, y);
        ctx.lineTo(x + sign * 5 * (1 - t), y - 6 * (1 - t));
        ctx.stroke();
      }
      if (mode === 2 && i < 4) {
        ctx.beginPath();
        ctx.arc(x, y - 8 * t, 1.5 * (1 + t), 0, Math.PI * 2);
        ctx.stroke();
      }
      if (mode === 3) ctx.fillRect(x - 1.5, y - 1.5, 3, 3);
      if (mode === 4) {
        ctx.beginPath();
        ctx.ellipse(
          x,
          y - 5 * t,
          1.25,
          3,
          sign * (0.52 + 3.5 * t),
          0,
          Math.PI * 2,
        );
        ctx.fill();
      }
    }
    ctx.restore();
  }
  function draw() {
    const w = canvas.clientWidth,
      h = canvas.clientHeight,
      dpr = window.devicePixelRatio || 1;
    if (!w || !h) return;
    const scale = Math.min(h / 144, Math.max(0.94, w / 810));
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, w, h);
    ctx.translate(w * 0.29, h - 18 * scale);
    ctx.scale(scale, scale);
    ctx.fillStyle = "#16151355";
    ctx.fillRect(-w / scale, 0, (2 * w) / scale, 1 / scale);
    ctx.save();
    ctx.translate((-w * 0.29) / scale, 18 - h / scale);
    effects.celebrate(w / scale, performance.now());
    ctx.restore();
    const index = flights.findLastIndex((f) => time >= f.start);
    const f = flights[index],
      elapsed = time - f.start;
    const { age, t, travel, lead, sideAge } = pose(f, elapsed);
    const distance = f.x + travel;
    ctx.translate(-lead, 0);
    for (const piece of pieces) {
      for (const offset of [-trackLength, 0, trackLength]) {
        const x = piece.x - distance + offset;
        if (
          x + piece.w - lead < (-w * 0.29) / scale ||
          x - lead > (w * 0.71) / scale
        )
          continue;
        if (piece.word) word(piece.word, x, piece.cell, piece.roof);
        else if (piece.img) {
          if (piece.img.naturalWidth)
            ctx.drawImage(piece.img, x, -piece.h, piece.w, piece.h);
        } else {
          ctx.fillStyle = ink;
          ctx.fillRect(x, -piece.roof, piece.w, piece.roof);
          ctx.fillStyle = orange;
          ctx.fillRect(x, -piece.roof, piece.w, 3);
        }
      }
    }
    const lift = f.from + (f.up - 0.5 * gravity * age) * age;
    const compression = elapsed / loadTime,
      sideT = sideAge / 0.065;
    const squash =
      elapsed < f.hold
        ? 0.72 * compression * (1 - compression)
        : 0.14 * Math.max(0, 1 - elapsed / 0.085);
    const side = sideT > 0 && sideT < 1 ? 0.48 * sideT * (1 - sideT) : 0;
    splash(elapsed, travel, f.from, f.impact);
    ctx.translate(radius * side, -lift - radius * (1 - squash));
    ctx.scale(1 + squash - side, 1 - squash + side * 0.5);
    const hop = index - fruitStart + t;
    const amount = Math.min(1, Math.max(0, Math.min(hop, 6 - hop) * 4));
    if (!effects.drawBall(t, lift, f.duration, age))
      ball(amount * amount * (3 - 2 * amount), t);
  }
  function resize() {
    const dpr = window.devicePixelRatio || 1;
    canvas.width = Math.round(canvas.clientWidth * dpr);
    canvas.height = Math.round(canvas.clientHeight * dpr);
    draw();
  }

  plan();
  time = pieces.find((piece) => piece.img).touchdown;
  fruitStart = flights.findLastIndex((f) => time >= f.start) - 1;
  resize();
  const resizeObserver = new ResizeObserver(resize);
  resizeObserver.observe(canvas);
  const motion = matchMedia("(prefers-reduced-motion: reduce)");
  let frame = 0,
    visible = false;
  function tick(now) {
    const flight = flights.findLastIndex((f) => time >= f.start);
    if (lastTime)
      time += effects.step(Math.min((now - lastTime) / 1000, 0.1), false);
    if (
      time >=
      flights[flight].start + flights[flight].duration + flights[flight].hold
    )
      effects.step(0, true);
    if (time >= period) {
      time -= period;
      plan();
    }
    draw();
    lastTime = now;
    frame = requestAnimationFrame(tick);
  }
  function sync() {
    cancelAnimationFrame(frame);
    lastTime = 0;
    canvas.parentElement.disabled = motion.matches;
    if (visible && !motion.matches && !document.hidden)
      frame = requestAnimationFrame(tick);
  }
  const control = canvas.parentElement;
  let previousTap = -Infinity;
  function activate(event) {
    const now = performance.now();
    if (!motion.matches && (event.detail === 0 || now - previousTap < 350)) {
      effects.activate(now);
      previousTap = -Infinity;
    } else previousTap = now;
  }
  control.addEventListener("click", activate);
  const observer = new IntersectionObserver(([entry]) => {
    visible = entry.isIntersecting;
    sync();
  });
  observer.observe(canvas);
  motion.addEventListener("change", sync);
  document.addEventListener("visibilitychange", sync);
  return () => {
    for (const { img } of campus) img.onload = null;
    control.removeEventListener("click", activate);
    observer.disconnect();
    resizeObserver.disconnect();
    motion.removeEventListener("change", sync);
    document.removeEventListener("visibilitychange", sync);
    cancelAnimationFrame(frame);
  };
}
