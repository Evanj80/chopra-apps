import { useId } from "react";

const palettes = [
  ["#0b1731", "#346b86", "#e5ad71", "#152e42", "#07111f"],
  ["#1d1939", "#654465", "#f2a66d", "#392745", "#141126"],
  ["#10272d", "#287c80", "#b9ddba", "#24515a", "#091e28"],
  ["#24192d", "#a95152", "#f3bf7b", "#5b3043", "#211321"],
  ["#18283e", "#465c82", "#b3c9e2", "#303d5f", "#0c172d"],
  ["#29231e", "#9e6741", "#f6d18d", "#5e4032", "#201b22"],
  ["#17262a", "#567467", "#e1ce86", "#3a5149", "#142124"],
  ["#202036", "#5b518c", "#dcb6cb", "#383255", "#141429"],
];
function hash(s: string) {
  let n = 2166136261;
  for (const c of s) n = Math.imul(n ^ c.charCodeAt(0), 16777619);
  return n >>> 0;
}
function random(seed: number) {
  let n = seed;
  return () => {
    n = (Math.imul(1664525, n) + 1013904223) >>> 0;
    return n / 4294967296;
  };
}
export function Artwork({
  title,
  wide = false,
}: {
  title: string;
  wide?: boolean;
}) {
  const uid = useId().replace(/:/g, "");
  const h = hash(title);
  const p = palettes[h % palettes.length];
  const r = random(h);
  const mode = h % 4;
  const sunX = 440 + (h % 90),
    sunY = 132 + (h % 55);
  const mountains = (base: number, amp: number, step: number) => {
    let d = "M -20 510 L -20 " + base;
    for (let x = -20; x <= 830; x += step)
      d += " L " + x + " " + (base - r() * amp);
    return d + " L 840 510 Z";
  };
  const ranges = [
    mountains(298, 78, 44),
    mountains(344, 82, 35),
    mountains(402, 72, 30),
    mountains(465, 60, 32),
  ];
  const stars = Array.from({ length: 115 }, (_, i) => (
    <circle
      key={i}
      cx={r() * 800}
      cy={r() * 290}
      r={r() * 1.2 + 0.25}
      fill="#fff"
      opacity={r() * 0.48 + 0.12}
    />
  ));
  const buildings = Array.from({ length: 40 }, (_, i) => {
    let x = i * 22 - 25,
      y = 335 - r() * 110,
      w = 10 + r() * 22;
    return (
      <g key={i}>
        <rect x={x} y={y} width={w} height={360 - y} fill={p[3]} />
        {Array.from({ length: 5 }, (_, j) => (
          <path
            key={j}
            d={"M " + (x + 3) + " " + (y + 9 + j * 10) + " h " + (w - 6)}
            stroke={p[2]}
            opacity={r() * 0.65}
            strokeWidth="1.3"
          />
        ))}
      </g>
    );
  });
  return (
    <svg
      className={"artwork " + (wide ? "wide" : "")}
      viewBox={wide ? "0 0 800 500" : "245 0 360 500"}
      preserveAspectRatio="xMidYMid slice"
      role="img"
      aria-label={"Original illustrated artwork for " + title}
    >
      <defs>
        <linearGradient id={uid + "sky"} x1="0" y1="0" x2=".15" y2="1">
          <stop stopColor={p[0]} />
          <stop offset=".56" stopColor={p[1]} />
          <stop offset=".78" stopColor={p[2]} />
          <stop offset="1" stopColor={p[3]} />
        </linearGradient>
        <radialGradient id={uid + "glow"}>
          <stop stopColor={p[2]} stopOpacity=".8" />
          <stop offset="1" stopColor={p[2]} stopOpacity="0" />
        </radialGradient>
        <linearGradient id={uid + "ground"} x2=".15" y2="1">
          <stop stopColor={p[3]} />
          <stop offset="1" stopColor={p[4]} />
        </linearGradient>
        <linearGradient id={uid + "shade"} x2="0" y2="1">
          <stop stopColor="#000" stopOpacity="0" />
          <stop offset="1" stopColor="#000" stopOpacity=".54" />
        </linearGradient>
      </defs>
      <rect width="800" height="500" fill={"url(#" + uid + "sky)"} />
      {stars}
      <circle cx={sunX} cy={sunY} r="135" fill={"url(#" + uid + "glow)"} />
      <circle
        cx={sunX}
        cy={sunY}
        r={mode === 0 ? 53 : 35}
        fill={p[2]}
        opacity=".93"
      />
      {mode === 0 && (
        <g fill="none" stroke={p[0]} opacity=".3">
          <ellipse
            cx={sunX}
            cy={sunY}
            rx="77"
            ry="12"
            transform={"rotate(-18 " + sunX + " " + sunY + ")"}
            strokeWidth="3"
          />
          <ellipse
            cx={sunX}
            cy={sunY}
            rx="83"
            ry="15"
            transform={"rotate(-18 " + sunX + " " + sunY + ")"}
          />
        </g>
      )}
      {mode === 1 && buildings}
      {mode === 2 ? (
        <g>
          <path d="M0 290 Q200 280 400 295 T800 286 V500 H0Z" fill={p[1]} />
          {Array.from({ length: 45 }, (_, i) => (
            <path
              key={i}
              d={
                "M " +
                r() * 760 +
                " " +
                (302 + i * 4.5) +
                " h " +
                (20 + r() * 130)
              }
              stroke={i % 3 ? p[2] : p[3]}
              opacity={0.1 + r() * 0.25}
              strokeWidth={1 + r() * 2}
            />
          ))}
        </g>
      ) : (
        ranges.map((d, i) => (
          <path
            key={i}
            d={d}
            fill={i === 0 ? p[1] : i === 1 ? p[3] : "url(#" + uid + "ground)"}
            opacity={i === 0 ? 0.82 : 1}
          />
        ))
      )}
      {mode === 2 && (
        <path
          d="M0 448 Q100 400 230 430 T500 420 T800 401 V500 H0Z"
          fill={p[4]}
        />
      )}
      {mode === 3 && (
        <g fill={p[4]}>
          <path d="M360 410 l25 -48 22 48 -5 48 h-37z" />
          <circle cx="385" cy="351" r="12" />
          <path d="M369 374 l-23 36 7 4 25-29 M401 374 l22 37 -7 4 -22-30" />
        </g>
      )}
      <rect width="800" height="500" fill={"url(#" + uid + "shade)"} />
    </svg>
  );
}
