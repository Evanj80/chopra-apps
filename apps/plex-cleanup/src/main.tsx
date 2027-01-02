import {libraryOrder, sixMonthsAgo} from "./library";
import React, {
  useEffect,
  useMemo,
  useRef,
  useState,
  createContext,
  useContext,
} from "react";
import { createRoot } from "react-dom/client";
import {
  BrowserRouter,
  Routes,
  Route,
  Link,
  NavLink,
  useLocation,
  useNavigate,
  useParams,
  useSearchParams,
} from "react-router-dom";
import {
  QueryClient,
  QueryClientProvider,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import Fuse from "fuse.js";
import {
  Bell,
  House,
  Clapperboard,
  Tv,
  Star,
  Activity,
  ChartColumn,
  Search,
  ChevronRight,
  ChevronLeft,
  ArrowUpRight,
  ArrowRight,
  HardDrive,
  ShieldCheck,
  LogOut,
  Check,
  X,
  List,
  LayoutGrid,
  Table2,
  SlidersHorizontal,
  Clock3,
  AlertTriangle,
  Trash2,
  Plus,
  Film,
  LockKeyhole,
  ChevronDown,
  Sparkles,
} from "lucide-react";
import { Artwork } from "./art";
import "./style.css";

type Person = { id: string; name: string };
type Version = { id: string; label: string; bytes: number; resolution: string };
type Item = {
  id: string;
  title: string;
  year: number;
  type: "movie" | "series" | "season" | "episode";
  parentId?: string;
  summary: string;
  genres: string[];
  bytes: number;
  files: number;
  stars: Person[];
  keepBy?: Person[];
  resolution?: string;
  codec?: string;
  bitrate?: number;
  monitoring: boolean;
  managed: boolean;
  blocked?: string;
  versions?: Version[];
  completed?: boolean;
  runtime?: number;
  imdbRating?: number;
  tmdbRating?: number;
  audio?: string[];
  languages?: string[];
  addedAt?: string;
  requester?: string;
  myPlays?: number; myLast?:string; myRequests?:string[]; requestCount?:number;
  plays?: number;
  viewerCount?: number;
  viewers?: string[];
  lastPlayed?: string;
  importedAt?: string;
  plexUrl?: string;
  overseerrUrl?: string;
  poster?: string;
  backdrop?: string;
  mediaVersions?: {
    resolution?: string;
    codec?: string;
    bitrate?: number;
    bytes?: number;
    audio?: string[];
    languages?: string[];
    parts?: number;
  }[];
};
type User = Person & {
  owner: boolean;
  approved: boolean;
  eligible: boolean;
  accessRequested?: boolean;
  deletionAdmin?: boolean;
};
type Session = {
  user: User | null;
  users?: Person[];
  fixture?: boolean;
  mode?: string;
  readOnly?: boolean;
  loginUrl?: string;
  memberManagement?: boolean;
  keepEnabled?: boolean;
  notificationsEnabled?: boolean;
  removalEnabled?: boolean;
  dryRun?: boolean;
  executionEnabled?: boolean;
};
type Storage = {
  capacity: number;
  used: number;
  free: number;
  logical: number;
  pending: number;
  reclaimed: number | null;
  measuredAt: string;
};
type Preview = {
  id: string;
  items: Item[];
  files: number;
  bytes: number;
  warnings: string[];
  required: string;
  large: boolean;
  expiresAt: string;
  remaining: number;
  resetAt: string;
  dryRun?: boolean;
  mode?: "files" | "stop";
};
type Job = {
  reviewAfter?: string;
  id: string;
  actor: string;
  items: Item[];
  files: number;
  bytes: number;
  status: string;
  deadline: string;
  results?: { id: string; status: string }[];
  dryRun?: boolean;
  userId?: string;
  mode?: "files" | "stop";
  own?: boolean;
};
type RemovalHistory = {
  jobs: Job[];
  queue: Job[];
  canReview: boolean;
  executionEnabled: boolean;
  dryRun: boolean;
  remaining: number;
  resetAt: string;
};
class ApiError extends Error {
  constructor(message: string, public status: number) {
    super(message);
  }
}
async function api<T>(path: string, body?: unknown, signal?:AbortSignal): Promise<T> {
  const res = await fetch("/api" + path, {
    signal,
    method: body === undefined ? "GET" : "POST",
    credentials: "same-origin",
    headers: body === undefined ? {} : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const data = await res.json().catch(() => null);
  if (!res.ok) throw new ApiError(data?.error || "Request failed", res.status);
  if (data === null) throw new ApiError("Invalid server response", res.status);
  return data;
}
// Links supplied by integrations must never execute script in the workspace.
function externalUrl(value?: string): string | undefined {
  if (!value) return undefined;
  try {
    const url = new URL(value);
    return ["https:", "http:"].includes(url.protocol) && !url.username && !url.password
      ? url.href
      : undefined;
  } catch {
    return undefined;
  }
}
const count = (n: number, word: string) =>
  n + " " + word + (n === 1 ? "" : "s");
const bytes = (n: number | undefined | null) => {
  if (n === undefined || n === null) return "Unknown";
  if (n >= 1e12) return (n / 1e12).toFixed(2).replace(/\.00$/, "") + " TB";
  if (n >= 1e9) return (n / 1e9).toFixed(n % 1e9 === 0 ? 0 : 1) + " GB";
  if (n >= 1e6) return (n / 1e6).toFixed(1) + " MB";
  return n + " B";
};
const date = (s: string) => {
  const d = new Date(s);
  return isNaN(d.getTime())
    ? "Unknown"
    : d.toLocaleDateString(undefined, {
        month: "short",
        day: "numeric",
        year: "numeric",
      });
};
const time = (s: string) => {
  const d = new Date(s);
  return isNaN(d.getTime())
    ? "Unknown"
    : d.toLocaleString(undefined, {
        month: "short",
        day: "numeric",
        hour: "numeric",
        minute: "2-digit",
      });
};
const navItems = [
  { to: "/", label: "Home", icon: House },
  { to: "/movies", label: "Movies", icon: Clapperboard },
  { to: "/shows", label: "TV Shows", icon: Tv },
  { to: "/starred", label: "Starred", icon: Star },
  { to: "/insights", label:"Insights",icon:ChartColumn },
  { to: "/activity", label: "Activity", icon: Activity },
];
const ctx = createContext<{
  user: User;
  demo: boolean;
  memberManagement: boolean;
  keepEnabled: boolean;
  removalEnabled: boolean;
  executionEnabled: boolean;
  disk?:DiskUsage|null;
  catalogReady: boolean;
  artRevision: number;
  items: Item[];
  selected: Set<string>;
  toggle: (id: string) => void;
  selectMany: (ids: string[]) => void;
  clear: () => void;
  notify: (m: string) => void;
  review: (ids: string[], mode?: string) => Promise<void>;
  refresh: () => void;
}>({} as never);
const useApp = () => useContext(ctx);
function Logo() {
  return (
    <span className="brand-mark" aria-hidden="true">
      <svg viewBox="0 0 40 40" fill="none">
        <path d="M9 7h10l13 13-13 13H9l13-13L9 7Z" fill="currentColor" />
        <path
          d="M8 13h7l7 7-7 7H8l7-7-7-7Z"
          fill="currentColor"
          opacity=".58"
        />
      </svg>
    </span>
  );
}
function Sidebar({
  user,
  demo,
  memberManagement,
  keepEnabled,
  removalEnabled,
}: {
  user: User;
  demo: boolean;
  memberManagement: boolean;
  keepEnabled: boolean;
  removalEnabled: boolean;
  storage?: Storage;
}) {
  return (
    <aside className="sidebar">
      <Link className="brand" to="/">
        <Logo />
        <span>
          <strong>Chopra Plex Purge</strong>
          <small>MEDIA WORKSPACE</small>
        </span>
      </Link>
      <div className="side-label">WORKSPACE</div>
      <nav className="side-nav">
        {navItems
          .filter((n) => n.to==="/insights" ? !demo : demo || ["/", "/movies", "/shows"].includes(n.to) || (keepEnabled && n.to === "/starred") || (removalEnabled && n.to === "/activity"))
          .map(({ to, label, icon: I }) => (
            <NavLink
              key={to}
              end={to === "/"}
              to={to}
              className={({ isActive }) => (isActive ? "active" : "")}
            >
              <I size={20} />
              <span>{label}</span>
            </NavLink>
          ))}
      </nav>
      {(demo || (user.owner && memberManagement)) && (
        <>
          <div className="side-label side-divider">MANAGE</div>
          <nav className="side-nav">
            {demo && <NavLink to="/storage">
              <HardDrive size={20} />
              Storage
            </NavLink>}
            {user.owner && (demo || memberManagement) && (
              <NavLink to={demo ? "/admin" : "/access"}>
                <ShieldCheck size={20} />
                {demo ? "Administration" : "Manage access"}
              </NavLink>
            )}
          </nav>
        </>
      )}
      <div className="side-bottom">
        <div className="private-icon">
          <LockKeyhole size={17} />
        </div>
        <div>
          <strong>{demo ? "Demo workspace" : "Plex workspace"}</strong>
          <small>{demo ? "Synthetic library" : removalEnabled ? "Removal requests enabled" : "Read-only library"}</small>
        </div>
      </div>
    </aside>
  );
}
type Inbox = {
  enabled: boolean;
  available: boolean;
  entries: {token: string; items: string[]; saved: boolean; until: string}[];
};

function Notifications() {
  const {user, items} = useApp();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const loc = useLocation();
  const [open, setOpen] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const key = ["notifications", user.id];
  const inbox = useQuery({
    queryKey: key,
    queryFn: ({signal}) => api<Inbox>("/notifications", undefined, signal),
    refetchInterval: 30000,
  });
  const entries = inbox.data?.entries || [];
  const titles = useMemo(() => new Map(items.map(i => [i.id, i.title])), [items]);
  const loadingLibrary = !useApp().catalogReady;
  const [focus, setFocus] = useState("");
  useEffect(() => {
    const token = loc.hash.match(/^#review=([0-9a-f]{32})$/)?.[1] || sessionStorage.getItem("reviewLink");
    if (!token || loadingLibrary || !inbox.data || inbox.isFetching) return;
    sessionStorage.removeItem("reviewLink");
    const entry = inbox.data.entries.find(e => e.token === token);
    if (entry?.items.length === 1 && titles.has(entry.items[0])) {
      setOpen(false);
      navigate("/item/" + encodeURIComponent(entry.items[0]), {replace: true});
    } else {
      setFocus(token);
      setOpen(true);
      navigate(loc.pathname + loc.search, {replace: true});
    }
  }, [loc, inbox.data, inbox.isFetching, navigate, titles, loadingLibrary]);
  async function preference(enabled: boolean) {
    setSaving(true);
    setError("");
    try {
      await qc.cancelQueries({queryKey: key});
      const result = await api<Inbox>("/notifications", {enabled});
      if (qc.getQueryData<Session>(["session"])?.user?.id === user.id) qc.setQueryData(key, result);
    } catch { setError("Could not save email settings. Try again."); }
    finally { setSaving(false); }
  }
  return <>
    <button className="icon-btn notice-bell" aria-label="Notifications" onClick={() => {setFocus(""); setOpen(true);}}>
      <Bell size={20}/>{entries.length > 0 && <span>{entries.length}</span>}
    </button>
    {open && <Dialog title="Notifications" onClose={() => setOpen(false)}>
      <div className="notice-list">
        {inbox.isLoading ? <p>Checking requests…</p> : inbox.isError ?
          <button className="outline-btn" onClick={() => void inbox.refetch()}>Retry notifications</button> : <>
          {focus && !entries.some(e => e.token === focus) && <p>This request is unavailable or has closed.</p>}
          {!entries.length && !focus && <p>No pending requests for your titles.</p>}
          {entries.filter(e => !focus || focus === e.token).map(e => (
            <section key={e.token}>
              <div className="notice-kind">
                {e.saved ? <Star size={15}/> : <Clock3 size={15}/>}
                {e.saved ? "Removal blocked" : "Removal requested"}
              </div>
              {e.items.map(id => titles.has(id) ? (
                <Link key={id} className="notice-title" to={"/item/" + encodeURIComponent(id)} onClick={() => setOpen(false)}>
                  <span>{titles.get(id)}</span><ArrowRight size={17}/>
                </Link>
              ) : <span key={id}>Waiting for library access</span>)}
              <p className="subtle">{e.saved ? "A member marked this title to keep." : Date.parse(e.until) > Date.now() ? "Mark to keep before " + time(e.until) : "Review period ended. Save while still pending."}</p>
            </section>
          ))}
          {focus && entries.some(e => e.token !== focus) && <button className="text-link" onClick={() => setFocus("")}>All notifications</button>}
          <div className="notice-settings">
          <label><input type="checkbox" checked={inbox.data?.enabled ?? false} disabled={saving || (!inbox.data?.available && !inbox.data?.enabled)} onChange={e => void preference(e.target.checked)}/> Email me about removal requests</label>
          <small className="subtle">{inbox.data?.available ? "Resend gets your Plex email and a private link. Titles stay in Plex Purge." : "Email unavailable. In app alerts are active."}</small>
          {error && <p role="alert">{error}</p>}
          </div>
        </>}
      </div>
    </Dialog>}
  </>;
}

function Header({ user, alerts }: { user: User; alerts: boolean }) {
  const navigate = useNavigate(),
    loc = useLocation(),
    [params] = useSearchParams();
  const [q, setQ] = useState(params.get("q") || "");
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (loc.pathname === "/search") setQ(params.get("q") || "");
  }, [loc.pathname, params]);
  useEffect(() => {
    const fn = (e: KeyboardEvent) => {
      if (
        ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") ||
        (e.key === "/" &&
          !(
            e.target instanceof HTMLInputElement ||
            e.target instanceof HTMLTextAreaElement
          ))
      ) {
        e.preventDefault();
        input.current?.focus();
      }
    };
    window.addEventListener("keydown", fn);
    return () => window.removeEventListener("keydown", fn);
  }, []);
  const title =
    navItems.find((n) => n.to === loc.pathname)?.label ||
    (
      {
        "/storage": "Storage",
        "/admin": "Administration",
        "/access": "Manage access",
        "/profile": "Profile",
        "/search": "Search",
      } as Record<string, string>
    )[loc.pathname] ||
    "Details";
  return (
    <header className="topbar">
      <div className="breadcrumb">
        <span>Workspace</span>
        <ChevronRight size={15} />
        <strong>{title}</strong>
      </div>
      <div className="top-actions">
        <form
          className="search-box"
          onSubmit={(e) => {
            e.preventDefault();
            navigate("/search?q=" + encodeURIComponent(q.trim()));
            input.current?.blur();
          }}
        >
          <Search size={18} />
          <input
            ref={input}
            aria-label="Search library"
            placeholder="Search library..."
            value={q}
            onChange={(e) => setQ(e.target.value)}
          />
          <kbd>⌘ K</kbd>
        </form>
        {alerts && <Notifications key={user.id}/>}
        <Link
          to="/profile"
          className="account"
          aria-label={"Profile for " + user.name}
        >
          <span className="avatar">{user.name.slice(0, 1)}</span>
          <span className="account-name">
            {user.name}
            <small>{user.owner ? "Owner" : user.deletionAdmin ? "Deletion admin" : "Member"}</small>
          </span>
          <ChevronDown size={15} />
        </Link>
      </div>
    </header>
  );
}
function MobileNav() {
  const { demo, keepEnabled, removalEnabled } = useApp();
  return (
    <nav className="mobile-nav" aria-label="Main navigation">
      {navItems
        .filter((n) => n.to==="/insights" ? !demo : demo || ["/", "/movies", "/shows"].includes(n.to) || (keepEnabled && n.to === "/starred") || (removalEnabled && n.to === "/activity"))
        .map(({ to, label, icon: I }) => (
          <NavLink
            end={to === "/"}
            key={to}
            to={to}
            className={({ isActive }) => (isActive ? "active" : "")}
          >
            <I size={21} />
            <span>{label}</span>
          </NavLink>
        ))}
    </nav>
  );
}
function PageHead({
  title,
  sub,
  children,
}: {
  title: string;
  sub?: string;
  children?: React.ReactNode;
}) {
  return (
    <div className="page-head">
      <div>
        <h1>{title}</h1>
        {sub && <p>{sub}</p>}
      </div>
      {children}
    </div>
  );
}
function Poster({
  item,
  selectMode = false,
}: {
  item: Item;
  selectMode?: boolean;
}) {
  const { selected, toggle, demo, removalEnabled } = useApp();
  const timer = useRef<ReturnType<typeof setTimeout>>();
  const held = useRef(false);
  const down = () => {
    held.current = false;
    if (!removalEnabled) return;
    timer.current = setTimeout(() => {
      held.current = true;
      toggle(item.id);
    }, 600);
  };
  const stop = () => {
    if (timer.current) clearTimeout(timer.current);
  };
  return (
    <div className="poster-wrap">
      <Link
        to={"/item/" + encodeURIComponent(item.id)}
        className="poster-link"
        onPointerDown={down}
        onPointerUp={stop}
        onPointerCancel={stop}
        onPointerLeave={stop}
        onClick={(e) => {
          if (held.current || selectMode) {
            e.preventDefault();
            if (selectMode && !held.current) toggle(item.id);
            held.current = false;
          }
        }}
      >
        <div className="poster-art">
          {demo ? <Artwork title={item.title} /> : <PlexArt item={item} />}
        </div>
        <span className="poster-title">{item.title}</span>
        {!demo && <small className="insight-line">{item.plays==null?"Plays unknown":count(item.plays,"play")+" · "+count(item.viewerCount??0,"viewer")}{item.importedAt && <><br/>Imported {date(item.importedAt)}</>}</small>}
      </Link>
      {removalEnabled && (
        <button
          className={"select-check " + (selected.has(item.id) ? "checked" : "")}
          aria-label={
            (selected.has(item.id) ? "Deselect " : "Select ") + item.title
          }
          onClick={() => toggle(item.id)}
        >
          {selected.has(item.id) && <Check size={15} />}
        </button>
      )}
    </div>
  );
}
function PlexArt({ item, wide = false }: { item: Item; wide?: boolean }) {
  const [failed, setFailed] = useState(false);
  const { artRevision } = useApp();
  useEffect(() => setFailed(false), [item.id, wide, artRevision]);
  const candidate = wide ? item.backdrop || item.poster : item.poster;
  // Only application-owned artwork routes may be requested.
  const src =
    candidate &&
    /^\/api\/art\/[a-zA-Z0-9_-]+\/(poster|backdrop)$/.test(candidate)
      ? candidate
      : undefined;
  if (failed || !src)
    return (
      <div className="plex-art-fallback" aria-label="Artwork unavailable">
        <Film size={wide ? 32 : 24} />
        <span>Artwork unavailable</span>
      </div>
    );
  return (
    <img
      className="plex-art"
      src={src + "?v=" + artRevision}
      alt=""
      loading={wide ? "eager" : "lazy"}
      decoding="async"
      onError={() => setFailed(true)}
    />
  );
}
type DiskUsage = {
  total: number;
  used: number;
  saved: number;
  requested: number;
  overlap: number;
  marksKnown: boolean;
};

function CapacityBar() {
  const { disk } = useApp();
  if (!disk || disk.total <= 0) return null;
  const { total, used, saved, requested, marksKnown, overlap } = disk;
  const percent = (100 * used) / total;
  const usage =
    percent.toLocaleString(undefined, { maximumFractionDigits: 1 }) + "%";
  const showMarks = marksKnown && saved + requested <= used;
  const sections = [
    {
      label: "Marked to keep",
      size: showMarks ? saved : 0,
      color: "var(--accent)",
    },
    {
      label: "Removal requested",
      size: showMarks ? requested : 0,
      color: "var(--danger)",
    },
    {
      label: showMarks ? "Other used" : "Used",
      size: showMarks ? used - saved - requested : used,
      color: "#8999b4",
    },
    { label: "Free", size: total - used, color: "var(--surface-3)" },
  ];
  return (
    <section className="panel capacity" aria-label="Media storage">
      <div className="capacity-head">
        <h2>Media storage</h2>
        <span>
          <strong>{usage} full</strong> · {bytes(used)} of {bytes(total)}
        </span>
      </div>
      <div
        className="capacity-track"
        role="meter"
        aria-label="Media storage used"
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={percent}
        aria-valuetext={usage + " full"}
      >
        {sections.map((s) => (
          <span
            key={s.label}
            style={{
              width: (100 * s.size) / total + "%",
              backgroundColor: s.color,
            }}
          />
        ))}
      </div>
      <div className="capacity-key">
        {sections.slice(showMarks ? 0 : 2).map((s) => (
          <span key={s.label}>
            <i style={{ backgroundColor: s.color }} />
            {s.label} <b>{bytes(s.size)}</b>
          </span>
        ))}
      </div>
      <p>
        {showMarks
          ? "Marks use estimated file sizes from your accessible libraries. Removal requests still occupy space."
          : "Disk usage is available, but marked file sizes could not be reconciled."}
        {showMarks &&
          overlap > 0 &&
          " " + bytes(overlap) + " in red also has a keep mark."}
      </p>
    </section>
  );
}
function PlexHome() {
  const { items, user, removalEnabled } = useApp();
  const qc = useQueryClient();
  const reload = () =>
    void qc.invalidateQueries({ queryKey: ["catalog", user.id] });
  const feature =
    items.find((i) => i.type === "movie") ||
    items.find((i) => i.type === "series");
  return (
    <>
      <PageHead
        title="Library overview"
        sub="Browse your authorized Plex library."
      >
        <div className="recommend-controls">
          <span className="sync-pill">
            <LockKeyhole size={13} /> {removalEnabled ? "Approval required" : "Read only"}
          </span>
          <button className="outline-btn" onClick={reload}>
            Refresh library
          </button>
        </div>
      </PageHead>
      <CapacityBar/>
      {removalEnabled && <RemovalSummary />}
      {feature && (
        <section className="spotlight">
          <div className="spot-art">
            <PlexArt item={feature} wide />
          </div>
          <div className="spot-overlay" />
          <div className="spot-content">
            <div className="eyebrow">
              <Sparkles size={15} /> LIBRARY SPOTLIGHT
            </div>
            <h2>{feature.title}</h2>
            <div className="spot-meta">
              {feature.year || "Year unknown"} ·{" "}
              {feature.type === "series" ? "TV show" : "Movie"}
            </div>
            <Link
              className="primary-btn"
              to={"/item/" + encodeURIComponent(feature.id)}
            >
              View details <ArrowRight size={17} />
            </Link>
          </div>
        </section>
      )}
      <section className="recommendations">
        <div className="section-head">
          <div>
            <div className="eyebrow muted-eyebrow">YOUR LIBRARY</div>
            <h2>Browse titles</h2>
          </div>
          <Link className="text-link" to="/movies">
            Browse movies <ArrowRight size={16} />
          </Link>
        </div>
        {items.length ? (
          <div className="poster-row">
            {items
              .filter((i) => i.type === "movie" || i.type === "series")
              .slice(0, 6)
              .map((i) => (
                <Poster key={i.id} item={i} />
              ))}
          </div>
        ) : (
          <p className="subtle">
            No titles are available in your authorized library.
          </p>
        )}
      </section>
    </>
  );
}
function Insights({ unique }: { unique?: number | null }) {
  const { items, user } = useApp();
  const [view, setView] = useState("old");
  const [limit, setLimit] = useState(30);
  const titles = useMemo(
    () => items.filter((i) => i.type === "movie" || i.type === "series"),
    [items],
  );
  const seen = titles.filter((i) => i.plays != null);
  const unwatched = seen.filter((i) => i.plays === 0);
  const cutoff = sixMonthsAgo();
  const old = unwatched
    .filter((i) => i.importedAt && Date.parse(i.importedAt) < cutoff)
    .sort((a, b) => libraryOrder(a, b, "earliest"));
  const mine = titles
    .filter((i) => i.myPlays || i.myLast)
    .sort((a, b) => (b.myLast || "").localeCompare(a.myLast || ""));
  const history = titles
    .flatMap((item) => (item.myRequests || []).map((when) => ({ item, when })))
    .sort((a, b) => b.when.localeCompare(a.when));
  const total = titles.reduce((n, i) => n + (i.bytes || 0), 0);
  const tabs = [
    ["old", "Unwatched over 6 months", old.length],
    ["mine", "My viewing", mine.length],
    ["history", "My requests", history.length],
  ] as const;
  const rows =
    view === "history"
      ? history
      : (view === "old" ? old : mine).map((item) => ({ item, when: "" }));
  const metrics = [
    [
      "Library size",
      total ? bytes(total) : "Unknown",
      count(titles.length, "title"),
    ],
    [
      "Recorded plays",
      seen.length
        ? seen.reduce((n, i) => n + i.plays!, 0).toLocaleString()
        : "Unknown",
      "Includes episode plays",
    ],
    [
      "Unique viewers",
      unique?.toLocaleString() ?? "Unknown",
      "Distinct Plex accounts",
    ],
    [
      "Unwatched",
      seen.length ? unwatched.length.toLocaleString() : "Unknown",
      "No recorded plays",
    ],
  ];
  return (
    <>
      <PageHead
        title="Insights"
        sub="Movies and series in your Plex library. Each series counts once."
      />
      <CapacityBar/>
      <div className="insight-grid">
        {metrics.map(([label, value, caption]) => (
          <div className="panel" key={label}>
            <span>{label}</span>
            <strong>{value}</strong>
            <small>{caption}</small>
          </div>
        ))}
      </div>
      <div className="insight-choices">
        {tabs.map(([id, label, n]) => (
          <button
            key={id}
            aria-pressed={view === id}
            onClick={() => {
              setView(id);
              setLimit(30);
            }}
          >
            {label} <span>{n}</span>
          </button>
        ))}
      </div>
      <section className="panel insight-list">
        <h2>
          {view === "old"
            ? "Oldest imports without a play"
            : view === "mine"
              ? user.name + " · Viewing history"
              : user.name + " · Request history"}
        </h2>
        <p className="subtle">
          {view === "old"
            ? "First imported more than six months ago with no recorded plays. Titles with missing dates or unknown plays are excluded."
            : view === "mine"
              ? count(
                  mine.reduce((n, i) => n + (i.myPlays || 0), 0),
                  "play",
                ) + " in your Plex profile. Sorted by your most recent viewing."
              : "Overseerr requests linked to your Plex account for current titles, excluding declined requests."}
        </p>
        {!rows.length && (
          <p className="subtle">
            {!seen.length && view === "old"
              ? "Plex history is unavailable."
              : "No matching records. Missing history or account links can leave gaps."}
          </p>
        )}
        {rows.slice(0, limit).map(({ item: i, when }, index) => (
          <Link
            className="insight-row"
            key={i.id + "-" + index}
            to={"/item/" + i.id}
          >
            <div>
              <strong>{i.title}</strong>
              <small>
                {[
                  i.type === "movie" ? "Movie" : "TV series",
                  i.year || "",
                  view === "mine"
                    ? i.myLast
                      ? "Last played " + date(i.myLast)
                      : ""
                    : view === "history"
                      ? when
                        ? "Requested " + date(when)
                        : "Date unavailable"
                      : "Imported " + date(i.importedAt!),
                ]
                  .filter(Boolean)
                  .join(" · ")}
              </small>
            </div>
            <div>
              <strong>
                {view === "mine"
                  ? count(i.myPlays || 0, "play")
                  : view === "history"
                    ? user.name
                    : bytes(i.bytes)}
              </strong>
              <small>
                {view === "mine"
                  ? i.bytes
                    ? bytes(i.bytes)
                    : "Size unknown"
                  : i.plays == null
                    ? "Plays unknown"
                    : count(i.plays, "play")}
              </small>
            </div>
            <ChevronRight size={16} />
          </Link>
        ))}
        {rows.length > limit && (
          <button className="outline-btn" onClick={() => setLimit(limit + 30)}>
            Show more
          </button>
        )}
      </section>
    </>
  );
}

function PreviewWait({ cancel }: { cancel: () => void }) {
  return (
    <Dialog title="Preparing removal preview" onClose={cancel}>
      <div className="dialog-body preview-wait" role="status">
        <span aria-hidden="true" />
        Checking your selection and file sizes. Nothing has been submitted.
      </div>
      <div className="dialog-actions">
        <button className="outline-btn" onClick={cancel}>
          Cancel preview
        </button>
      </div>
    </Dialog>
  );
}

function PlexLibrary({ kind }: { kind: "movie" | "series" | "search" | "starred" }) {
  const { items, user, removalEnabled, selected, selectMany } = useApp(),
    [params] = useSearchParams();
  const [q, setQ] = useState(params.get("q") || "");
  const [limit, setLimit] = useState(120);
  const [f,setF]=useState<Record<string,string>>({});
  const update=(k:string,v:string)=>{setF(old=>({...old,[k]:v}));setLimit(120)};
  const [sort, setSort] = useState("title"),
    [resolution, setResolution] = useState(""),
    [codec, setCodec] = useState("");
  const sentinel = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    setQ(params.get("q") || "");
    setLimit(120);
  }, [params, kind]);
  useEffect(() => {
    const el = sentinel.current;
    if (!el || !("IntersectionObserver" in window)) return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) setLimit((n) => n + 120);
      },
      { rootMargin: "400px" },
    );
    observer.observe(el);
    return () => observer.disconnect();
  }, [limit, q]);
  const base = useMemo(
    () =>
      items.filter((i) =>
        kind === "starred"
          ? !!i.keepBy?.some((p) => p.id === user.id)
          : kind === "search"
          ? i.type === "movie" || i.type === "series"
          : i.type === kind,
      ),
    [items, kind, user.id],
  );
  const fuse = useMemo(
    () =>
      new Fuse(base, {
        keys: ["title", "genres"],
        threshold: 0.34,
        ignoreLocation: true,
      }),
    [base],
  );
  const results = useMemo(() => {
    const found = q.trim()
      ? fuse.search(q.trim()).map((r) => r.item)
      : [...base];
    return found
      .filter(
        (i) =>
          (!resolution || i.resolution === resolution) &&
          (!codec || i.codec === codec) &&
          (!f.genre || i.genres?.includes(f.genre)) &&
          (!f.year || String(i.year)===f.year) &&
          (!f.language || i.languages?.includes(f.language)) &&
          (!f.viewer || i.viewers?.includes(f.viewer)) &&
          (!f.requester || i.requester===f.requester) &&
          (!f.keep || (f.keep==="Marked")===!!i.keepBy?.length) &&
          (!f.watches || (f.watches==="Unknown" ? i.plays==null : i.plays!=null && (f.watches==="No plays"?i.plays===0:f.watches==="One play"?i.plays===1:i.plays>0))) &&
          (!f.maxPlays || (i.plays!=null && i.plays<=Number(f.maxPlays))) &&
          (!f.min || (i.bytes>0 && i.bytes>=Number(f.min)*1e9)) &&
          (!f.max || (i.bytes>0 && i.bytes<=Number(f.max)*1e9)) &&
          (!f.before || (!!i.importedAt && i.importedAt.slice(0,10)<=f.before)) &&
          (!f.added || (!!i.addedAt && i.addedAt.slice(0,10)>=f.added)) &&
          (!f.multi || (i.mediaVersions?.length||0)>1) &&
          (!f.low || (!!i.bitrate && i.bitrate<25000)),
      )
      .sort((a, b) => {
        if (["least","earliest","viewers","oldest"].includes(sort)) return libraryOrder(a,b,sort);
        if (sort === "size") return (b.bytes || 0) - (a.bytes || 0);
        if (sort === "year") return (b.year || 0) - (a.year || 0);
        if (sort === "added")
          return (b.addedAt || "").localeCompare(a.addedAt || "");
        if (sort === "bitrate") return (b.bitrate || 0) - (a.bitrate || 0);
        return q.trim() ? 0 : a.title.localeCompare(b.title);
      });
  }, [base, fuse, q, sort, resolution, codec, f]);
  const resolutions = [
    ...new Set(base.map((i) => i.resolution).filter((v): v is string => !!v)),
  ].sort();
  const codecs = [
    ...new Set(base.map((i) => i.codec).filter((v): v is string => !!v)),
  ].sort();
  return (
    <>
      <PageHead
        title={
          kind === "movie"
            ? "Movies"
            : kind === "series"
              ? "TV Shows"
              : kind === "starred"
                ? "Starred"
              : "Search results"
        }
        sub={kind === "starred" ? "Titles you have marked to keep." : "Browse your authorized Plex library."}
      />
      {kind === "search" && (
        <input
          className="field search-inline"
          aria-label="Search terms"
          placeholder="Search titles"
          value={q}
          onChange={(e) => {
            setQ(e.target.value);
            setLimit(120);
          }}
        />
      )}
      <div className="library-toolbar">
        <span className="count-label">{count(results.length, "title")}</span>
        <div className="toolbar-right">
          {removalEnabled && results.length > 0 && (
            <button className="outline-btn" onClick={() => selectMany(results.slice(0, limit).map((i) => i.id))}>
              {results.slice(0, limit).every((i) => selected.has(i.id)) ? "Deselect shown" : "Select shown"}
            </button>
          )}
          <label className="sort-label">
            Sort{" "}
            <select
              value={sort}
              onChange={(e) => {
                setSort(e.target.value);
                setLimit(120);
              }}
            >
              <option value="title">Title A–Z</option>
              <option value="size">Largest first</option>
              <option value="year">Release date</option>
              <option value="least">Fewest plays, earliest import</option>
              <option value="earliest">Earliest import</option>
              <option value="viewers">Fewest viewers</option>
              <option value="oldest">Oldest in Plex</option>
              <option value="added">Newest in Plex</option>
              <option value="bitrate">Highest bitrate</option>
            </select>
          </label>
          {resolutions.length > 0 && (
            <label className="sort-label">
              Resolution{" "}
              <select
                value={resolution}
                onChange={(e) => {
                  setResolution(e.target.value);
                  setLimit(120);
                }}
              >
                <option value="">Any</option>
                {resolutions.map((v) => (
                  <option key={v}>{v}</option>
                ))}
              </select>
            </label>
          )}
          {codecs.length > 0 && (
            <label className="sort-label">
              Codec{" "}
              <select
                value={codec}
                onChange={(e) => {
                  setCodec(e.target.value);
                  setLimit(120);
                }}
              >
                <option value="">Any</option>
                {codecs.map((v) => (
                  <option key={v}>{v}</option>
                ))}
              </select>
            </label>
          )}
        </div>
      </div>
      <details className="insight-filters panel">
        <summary>Filters · {Object.values(f).filter(Boolean).length + Number(!!resolution) + Number(!!codec)} active</summary>
        <div>
        {Object.entries({
          watches:["Plays",["No plays","One play","Any plays","Unknown"]],
          viewer:["Watched by",base.flatMap(i=>i.viewers||[])],
          requester:["Requested by",base.map(i=>i.requester||"")],
          genre:["Genre",base.flatMap(i=>i.genres||[])],
          year:["Release year",base.map(i=>String(i.year||""))],
          language:["Language",base.flatMap(i=>i.languages||[])],
          keep:["Keep marks",["Marked","Unmarked"]]
        } as Record<string,[string,string[]]>).map(([k,[label,values]])=>
          <label key={k}>{label}<select className="field" value={f[k]||""} onChange={e=>update(k,e.target.value)}>
          <option value="">Any</option>{[...new Set(values.filter(Boolean))].sort().map(v=><option key={v}>{v}</option>)}</select></label>)}
        {Object.entries({maxPlays:"Maximum plays",min:"Minimum GB",max:"Maximum GB",before:"Imported on or before (UTC)",added:"Added to Plex since (UTC)"}).map(([k,label])=>
          <label key={k}>{label}<input className="field" type={["before","added"].includes(k)?"date":"number"} min="0" value={f[k]||""} onChange={e=>update(k,e.target.value)}/></label>)}
        {Object.entries({multi:"Multiple versions",low:"Below 25 Mbps"}).map(([k,label])=><label key={k}><input type="checkbox" checked={!!f[k]} onChange={e=>update(k,e.target.checked?"yes":"")}/> {label}</label>)}
        <button className="outline-btn" onClick={()=>{setF({});setResolution("");setCodec("");setLimit(120)}}>Clear filters</button>
        </div>
        <p className="subtle">Plays come from Plex history. Series count episode plays. Import dates use the first recorded manager import. Unknown values sort last.</p>
      </details>
      {["least","viewers"].includes(sort)&&!base.some(i=>i.plays!=null)&&<p role="status">Plex history unavailable. Play counts are unknown.</p>}
      {["least","earliest"].includes(sort)&&!base.some(i=>i.importedAt)&&<p role="status">Import history unavailable. Use Oldest in Plex for library dates.</p>}
      {results.length ? (
        <>
          <div className="poster-grid">
            {results.slice(0, limit).map((i) => (
              <Poster key={i.id} item={i} />
            ))}
          </div>
          {limit < results.length && (
            <button
              ref={sentinel}
              className="outline-btn load-more"
              onClick={() => setLimit((n) => n + 120)}
            >
              Load more titles
            </button>
          )}
        </>
      ) : (
        <div className="empty">
          <Search size={26} />
          <h2>No matching titles</h2>
        </div>
      )}
    </>
  );
}
function PlexKeepPanel({ item }: { item: Item }) {
  const { user, items, notify } = useApp();
  const qc = useQueryClient();
  const [busy, setBusy] = useState(false);
  const own = !!item.keepBy?.some((p) => p.id === user.id);
  const related = useMemo(() => {
    const byId = new Map(items.map((i) => [i.id, i]));
    function ancestors(id: string): Set<string> {
      const seen = new Set<string>();
      let parent = byId.get(id)?.parentId;
      while (parent && !seen.has(parent)) {
        seen.add(parent);
        parent = byId.get(parent)?.parentId;
      }
      return seen;
    }
    const parents = ancestors(item.id);
    return items.filter((i) => i.id !== item.id && !!i.keepBy?.length &&
      (parents.has(i.id) || ancestors(i.id).has(item.id)));
  }, [items, item.id]);
  async function toggleKeep() {
    if (busy) return;
    setBusy(true);
    const key = ["catalog", user.id];
    try {
      const result = await api<{ keepBy: Person[] }>("/keep", { id: item.id, starred: !own });
      // A completed request must never restore a previous account's catalog.
      const session = qc.getQueryData<Session>(["session"]);
      if (session?.user?.id !== user.id || !session.user.approved || !session.user.eligible) return;
      await qc.cancelQueries({ queryKey: key, exact: true });
      const current = qc.getQueryData<Session>(["session"]);
      if (current?.user?.id !== user.id || !current.user.approved || !current.user.eligible) return;
      qc.setQueryData<{ items: Item[] }>(key, (old) => old && ({
        ...old,
        items: old.items.map((i) => i.id === item.id ? { ...i, keepBy: result.keepBy || [] } : i),
      }));
      void qc.invalidateQueries({queryKey: ["notifications", user.id]});
      void qc.invalidateQueries({queryKey: ["removals", user.id]});
      notify(own ? "Removed your keep mark" : "Marked to keep");
    } catch (e) {
      notify((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="panel plex-keep-panel">
      <div className="section-head">
        <div>
          <h2>Keep this title</h2>
          <p className="subtle">Saving blocks removal requests that include this title.</p>
        </div>
        <button className={own ? "outline-btn pressed" : "primary-btn"} disabled={busy}
          aria-pressed={own} onClick={() => void toggleKeep()}>
          <Star size={17} fill={own ? "currentColor" : "none"} />
          {busy ? "Saving…" : own ? "Remove my keep" : "Mark to keep"}
        </button>
      </div>
      {!!item.keepBy?.length && (
        <div className="warning-box">
          <AlertTriangle size={20} />
          <p>Marked to keep by {item.keepBy.map((p) => p.name).join(", ")}. Removal is blocked while saved.</p>
        </div>
      )}
      {related.length > 0 && (
        <div className="warning-box">
          <AlertTriangle size={20} />
          <div>
            <p>Related titles have keep marks.</p>
            {related.slice(0, 8).map((r) => (
              <p key={r.id}><Link className="text-link" to={"/item/" + encodeURIComponent(r.id)}>{r.title}</Link> · {r.keepBy?.map((p) => p.name).join(", ")}</p>
            ))}
            {related.length > 8 && <p>And {related.length - 8} more related titles.</p>}
          </div>
        </div>
      )}
    </section>
  );
}
function PlexDetail() {
  const { id } = useParams(),
    { items, keepEnabled, removalEnabled, selected, toggle, review } = useApp(),
    navigate = useNavigate();
  const [scopeMode, setScopeMode] = useState<"files" | "stop">("files");
  useEffect(() => setScopeMode("files"), [id]);
  const item = items.find((i) => i.id === id);
  if (!item)
    return (
      <div className="empty">
        <h2>Title unavailable</h2>
        <Link to="/">Return home</Link>
      </div>
    );
  const children = items.filter((i) => i.parentId === item.id);
  const parent = items.find((i) => i.id === item.parentId);
  const completedSeason = item.type === "episode" && parent?.type === "season" && parent.completed === true ? parent : undefined;
  return (
    <>
      <button className="back-link" onClick={() => navigate(-1)}>
        <ChevronLeft size={17} /> Back to library
      </button>
      <section className="detail-hero">
        <div className="detail-back">
          <PlexArt item={item} wide />
        </div>
        <div className="detail-overlay" />
        <div className="detail-content">
          <div className="detail-poster">
            <PlexArt item={item} />
          </div>
          <div className="detail-info">
            <div className="eyebrow">
              <Film size={15} /> {item.type.toUpperCase()}
            </div>
            <h1>{item.title}</h1>
            {item.year > 0 && (
              <div className="detail-meta">
                <span>{item.year}</span>
              </div>
            )}
            {item.runtime && <p>{item.runtime} min</p>}
            <p>{item.summary || "No synopsis available."}</p>
            <div className="genre-tags">
              {item.genres?.map((g) => (
                <span key={g}>{g}</span>
              ))}
            </div>
            {removalEnabled && (
              <div className="detail-actions">
                {item.type !== "series" && (
                  <select className="field scope-select" aria-label="Removal scope" value={scopeMode}
                    onChange={(e) => setScopeMode(e.target.value as "files" | "stop")}>
                    <option value="files">Files only</option>
                    <option value="stop">Files and stop future downloads</option>
                  </select>
                )}
                <button className="primary-btn" onClick={() => void review([item.id], item.type === "series" ? "stop" : scopeMode)}>
                  <ShieldCheck size={17} /> Preview removal
                </button>
                <button className="outline-btn" aria-pressed={selected.has(item.id)} onClick={() => toggle(item.id)}>
                  {selected.has(item.id) ? <Check size={16} /> : <Plus size={16} />}
                  {selected.has(item.id) ? "Selected" : "Select"}
                </button>
              </div>
            )}
          </div>
        </div>
      </section>
      {removalEnabled && completedSeason && (
        <div className="warning-box">
          <AlertTriangle size={19} />
          <div>
            <strong>This season is marked complete</strong>
            <p>Consider reviewing the whole season to keep its episodes together.</p>
            <button className="text-link" onClick={() => void review([completedSeason.id], "files")}>
              Preview {completedSeason.title} <ArrowRight size={15} />
            </button>
          </div>
        </div>
      )}
      {keepEnabled && <PlexKeepPanel key={item.id} item={item} />}
      <section className="panel plex-metadata">
        <h2>Media information</h2>
        <dl className="facts">
          {[
            ["Size", item.bytes ? bytes(item.bytes) : "Unknown"],
            ["Files", item.files ? String(item.files) : "Unknown"],
            ["Resolution", item.resolution || "Unknown"],
            ["Codec", item.codec || "Unknown"],
            ["Bitrate", item.bitrate ? item.bitrate + " kbps" : "Unknown"],
            ["Audio", item.audio?.join(", ") || "Unknown"],
            ["Languages", item.languages?.join(", ") || "Unknown"],
            ["Recorded plays", item.plays?.toString() ?? "Unknown"],
            ["Unique viewers", item.viewerCount?.toString() ?? "Unknown"],
            ["Watched by", item.viewerCount===0?"None recorded":[...(item.viewers||[]), ...((item.viewerCount||0)>(item.viewers?.length||0)?["Name unavailable"]:[])].join(", ")||"Unknown"],
            ["Last played", item.lastPlayed ? date(item.lastPlayed) : "Unknown"],
            ["First requested by", item.requester || "Name unavailable"],
            ["First download import", item.importedAt ? date(item.importedAt) : "Unknown"],
            ["Added to Plex", item.addedAt ? date(item.addedAt) : "Unknown"],
          ].map(([k, v]) => (
            <div key={k}>
              <dt>{k}</dt>
              <dd>{v}</dd>
            </div>
          ))}
        </dl>
        {!!item.mediaVersions?.length && (
          <>
            <hr />
            <h3>Media versions</h3>
            {item.mediaVersions.map((v, i) => (
              <div className="episode-link" key={i}>
                <div>
                  <strong>Version {i + 1}</strong>
                  <p className="subtle">
                    {[
                      v.resolution,
                      v.codec,
                      v.bitrate ? v.bitrate + " kbps" : undefined,
                      v.audio?.join(", "),
                    ]
                      .filter(Boolean)
                      .join(" · ") || "Unknown format"}
                  </p>
                </div>
                <span>{v.bytes ? bytes(v.bytes) : "Unknown size"}</span>
              </div>
            ))}
          </>
        )}
      </section>
      {children.length > 0 && (
        <section className="children">
          <h2>{item.type === "series" ? "Seasons" : "Episodes"}</h2>
          {children.map((c) => (
            <div className="child-row plex-child" key={c.id}>
              <Link to={"/item/" + encodeURIComponent(c.id)}>{c.title}</Link>
              {removalEnabled && (
                <button className="outline-btn" aria-pressed={selected.has(c.id)} onClick={() => toggle(c.id)}>
                  {selected.has(c.id) ? "Selected" : "Select"}
                </button>
              )}
              <Link aria-label={"View " + c.title} to={"/item/" + encodeURIComponent(c.id)}><ChevronRight size={16} /></Link>
            </div>
          ))}
        </section>
      )}
    </>
  );
}
function Home() {
  const { items } = useApp();
  const [category, setCategory] = useState("large");
  const st = useQuery({
    queryKey: ["storage"],
    queryFn: () => api<Storage>("/storage"),
  }).data;
  const jobs =
    useQuery({
      queryKey: ["activity"],
      queryFn: () => api<{ jobs: Job[] }>("/activity"),
      refetchInterval: 5000,
    }).data?.jobs || [];
  const ranked = useMemo(
    () =>
      items
        .filter((i) => i.type === "movie" && i.managed && !i.blocked)
        .sort((a, b) => b.bytes - a.bytes),
    [items],
  );
  const feature = ranked[0];
  const recommendations =
    category === "duplicates"
      ? items.filter((i) => (i.versions?.length || 0) > 1)
      : category === "completed"
        ? items.filter((i) => i.type === "series" && i.completed === true)
        : category === "bitrate"
          ? items.filter(
              (i) =>
                i.type === "movie" &&
                i.bitrate !== undefined &&
                i.bitrate < 25000,
            )
          : category === "artwork"
            ? items.filter((i) => !!i.blocked)
            : ranked.slice(1);
  const rec = recommendations.slice(0, 6);
  const reason = (i: Item) =>
    category === "duplicates"
      ? "Multiple versions"
      : category === "completed"
        ? "Confirmed completed series"
        : category === "bitrate"
          ? "Below 25 Mbps"
          : category === "artwork"
            ? "Fix Match · owner review"
            : bytes(i.bytes) + " · large title";
  const categoryTitle = (
    {
      large: "Large titles",
      duplicates: "Duplicate versions",
      completed: "Completed series",
      bitrate: "Low bitrate",
      artwork: "Artwork review",
    } as Record<string, string>
  )[category];
  return (
    <>
      <PageHead
        title="Library overview"
        sub="Your shared Plex library, at a glance."
      >
        <span className="sync-pill">
          <i /> Demo library
        </span>
      </PageHead>
      {jobs
        .filter((j) => j.status === "pending")
        .map((j) => (
          <Pending key={j.id} job={j} />
        ))}
      {feature && (
        <section className="spotlight">
          <div className="spot-art">
            <Artwork title={feature.title} wide />
          </div>
          <div className="spot-overlay" />
          <div className="spot-content">
            <div className="eyebrow">
              <Sparkles size={15} /> LIBRARY SPOTLIGHT
            </div>
            <h2>{feature.title}</h2>
            <div className="spot-meta">
              <span>{feature.year}</span>
              <b>·</b>
              <span>Movie</span>
              <b>·</b>
              <span>{feature.resolution || "HD"}</span>
            </div>
            <p>One of your largest titles · {bytes(feature.bytes)}</p>
            <Link className="primary-btn" to={"/item/" + feature.id}>
              View details <ArrowRight size={17} />
            </Link>
          </div>
        </section>
      )}
      {st && <StorageStrip st={st} />}
      <section className="recommendations">
        <div className="section-head">
          <div>
            <div className="eyebrow muted-eyebrow">CURATED FOR REVIEW</div>
            <h2>{categoryTitle}</h2>
            <p>Explore suggestions without selecting any media.</p>
          </div>
          <div className="recommend-controls">
            <select
              aria-label="Recommendation type"
              value={category}
              onChange={(e) => setCategory(e.target.value)}
            >
              <option value="large">Large titles</option>
              <option value="duplicates">Duplicate versions</option>
              <option value="completed">Completed series</option>
              <option value="bitrate">Low bitrate</option>
              <option value="artwork">Artwork review</option>
            </select>
            <Link className="text-link" to="/movies">
              Browse movies <ArrowRight size={16} />
            </Link>
          </div>
        </div>
        {rec.length ? (
          <div className="poster-row">
            {rec.map((i) => (
              <div key={i.id} className="recommend-card">
                <Poster item={i} />
                <small>{reason(i)}</small>
              </div>
            ))}
          </div>
        ) : (
          <p className="subtle">No matching suggestions right now.</p>
        )}
      </section>
    </>
  );
}
function StorageStrip({ st }: { st: Storage }) {
  return (
    <section className="storage-strip">
      <div className="storage-icon">
        <HardDrive size={23} />
      </div>
      <div className="storage-meter">
        <div className="meter-title">
          <strong>Storage capacity</strong>
          <span>
            {bytes(st.used)} used of {bytes(st.capacity)}
          </span>
        </div>
        <div className="meter">
          <i
            style={{
              width: Math.min(100, (st.used / st.capacity) * 100) + "%",
            }}
          />
        </div>
        <div className="meter-foot">
          <span>{bytes(st.free)} free</span>
          <span>{Math.round((st.used / st.capacity) * 100)}% used</span>
        </div>
      </div>
      <Link className="outline-btn" to="/storage">
        View breakdown <ChevronRight size={16} />
      </Link>
    </section>
  );
}
function Library({
  kind,
}: {
  kind: "movie" | "series" | "starred" | "search";
}) {
  const { items, selected, clear, review } = useApp();
  const [params] = useSearchParams();
  const [view, setView] = useState<"grid" | "list" | "table">("grid"),
    [select, setSelect] = useState(false),
    [filters, setFilters] = useState(false),
    [sort, setSort] = useState("title"),
    [genre, setGenre] = useState(""),
    [resolution, setResolution] = useState(""),
    [star, setStar] = useState(""),
    [min, setMin] = useState(""),
    [completion, setCompletion] = useState(""),
    [managed, setManaged] = useState("");
  const [search, setSearch] = useState(params.get("q") || "");
  useEffect(() => setSearch(params.get("q") || ""), [params]);
  const base = useMemo(
    () =>
      items.filter((i) =>
        kind === "search" ? true : kind === "starred" ? true : i.type === kind,
      ),
    [items, kind],
  );
  return (
    <LibraryBody
      {...{
        kind,
        base,
        view,
        setView,
        select,
        setSelect,
        filters,
        setFilters,
        sort,
        setSort,
        genre,
        setGenre,
        resolution,
        setResolution,
        star,
        setStar,
        min,
        setMin,
        completion,
        setCompletion,
        managed,
        setManaged,
        search,
        setSearch,
        selected,
        clear,
        review,
      }}
    />
  );
}
type LibraryProps = {
  kind: "movie" | "series" | "starred" | "search";
  base: Item[];
  view: "grid" | "list" | "table";
  setView: (v: "grid" | "list" | "table") => void;
  select: boolean;
  setSelect: (v: boolean) => void;
  filters: boolean;
  setFilters: (v: boolean) => void;
  sort: string;
  setSort: (v: string) => void;
  genre: string;
  setGenre: (v: string) => void;
  resolution: string;
  setResolution: (v: string) => void;
  star: string;
  setStar: (v: string) => void;
  min: string;
  setMin: (v: string) => void;
  completion: string;
  setCompletion: (v: string) => void;
  managed: string;
  setManaged: (v: string) => void;
  search: string;
  setSearch: (v: string) => void;
  selected: Set<string>;
  clear: () => void;
  review: (ids: string[], mode?: string) => Promise<void>;
};
function LibraryBody(p: LibraryProps) {
  const { user, items, toggle } = useApp();
  const {
    kind,
    view,
    setView,
    select,
    setSelect,
    filters,
    setFilters,
    sort,
    setSort,
    genre,
    setGenre,
    resolution,
    setResolution,
    star,
    setStar,
    min,
    setMin,
    completion,
    setCompletion,
    managed,
    setManaged,
    search,
    setSearch,
    selected,
  } = p;
  const [year, setYear] = useState(""),
    [requester, setRequester] = useState(""),
    [max, setMax] = useState(""),
    [added, setAdded] = useState(""),
    [duplicates, setDuplicates] = useState(false),
    [lowBitrate, setLowBitrate] = useState(false);
  const base = useMemo(
    () =>
      kind === "starred"
        ? items.filter((i) => i.stars?.some((s) => s.id === user.id))
        : p.base,
    [kind, items, user.id, p.base],
  );
  const fuse = useMemo(
    () =>
      new Fuse(base, {
        keys: ["title", "genres"],
        threshold: 0.34,
        ignoreLocation: true,
      }),
    [base],
  );
  const results = useMemo(() => {
    let a =
      kind === "search" && search.trim()
        ? fuse.search(search.trim()).map((x) => x.item)
        : [...base];
    a = a.filter(
      (i) =>
        (!genre || i.genres?.includes(genre)) &&
        (!resolution || i.resolution === resolution) &&
        (!star || (star === "yes") === !!i.stars?.length) &&
        (!min || i.bytes >= Number(min) * 1e9) &&
        (!completion || (completion === "complete") === i.completed) &&
        (!managed || (managed === "yes") === i.managed) &&
        (!year || String(i.year) === year) &&
        (!requester || i.requester === requester) &&
        (!max || i.bytes <= Number(max) * 1e9) &&
        (!added || (!!i.addedAt && i.addedAt.slice(0, 10) >= added)) &&
        (!duplicates || (i.versions?.length || 0) > 1) &&
        (!lowBitrate || (i.bitrate !== undefined && i.bitrate < 25000)),
    );
    return a.sort((x, y) =>
      sort === "size-desc"
        ? y.bytes - x.bytes
        : sort === "size-asc"
          ? x.bytes - y.bytes
          : sort === "year"
            ? y.year - x.year
            : sort === "stars"
              ? (y.stars?.length || 0) - (x.stars?.length || 0)
              : sort === "rating"
                ? (y.imdbRating ?? -1) - (x.imdbRating ?? -1)
                : sort === "episodes"
                  ? items.filter(
                      (i) =>
                        i.type === "episode" &&
                        items.some(
                          (s) => s.id === i.parentId && s.parentId === y.id,
                        ),
                    ).length -
                    items.filter(
                      (i) =>
                        i.type === "episode" &&
                        items.some(
                          (s) => s.id === i.parentId && s.parentId === x.id,
                        ),
                    ).length
                  : sort === "files"
                    ? y.files - x.files
                    : sort === "bitrate"
                      ? (x.bitrate || 0) - (y.bitrate || 0)
                      : sort === "added"
                        ? (y.addedAt || "").localeCompare(x.addedAt || "")
                        : kind === "search" && search
                          ? 0
                          : x.title.localeCompare(y.title),
    );
  }, [
    base,
    fuse,
    kind,
    search,
    genre,
    resolution,
    star,
    min,
    completion,
    managed,
    sort,
    year,
    requester,
    max,
    added,
    duplicates,
    lowBitrate,
    items,
  ]);
  const genres = [...new Set(base.flatMap((i) => i.genres || []))].sort();
  const title =
    kind === "movie"
      ? "Movies"
      : kind === "series"
        ? "TV Shows"
        : kind === "starred"
          ? "Starred"
          : "Search results";
  return (
    <>
      <PageHead
        title={title}
        sub={
          kind === "starred"
            ? "Your favorites across the shared library."
            : kind === "search"
              ? "Find titles across your authorized library."
              : "Browse and review your shared " +
                (kind === "movie" ? "movie" : "television") +
                " library."
        }
      />
      <div className="library-toolbar">
        <div className="toolbar-left">
          <span className="count-label">
            {results.length} {results.length === 1 ? "title" : "titles"}
          </span>
          <button
            className={"outline-btn " + (filters ? "pressed" : "")}
            onClick={() => setFilters(!filters)}
          >
            <SlidersHorizontal size={16} /> Filters
          </button>
          <button
            className={"outline-btn " + (select ? "pressed" : "")}
            onClick={() => setSelect(!select)}
          >
            <Check size={16} /> {select ? "Done selecting" : "Select"}
          </button>
        </div>
        <div className="toolbar-right">
          <label className="sort-label">
            Sort{" "}
            <select
              value={sort}
              onChange={(e) => setSort(e.target.value)}
              aria-label="Sort titles"
            >
              <option value="title">Title A–Z</option>
              <option value="size-desc">Largest first</option>
              <option value="size-asc">Smallest first</option>
              <option value="year">Release date</option>
              <option value="added">Date added</option>
              <option value="stars">Star count</option>
              <option value="rating">IMDb rating</option>
              <option value="episodes">Episode count</option>
              <option value="files">File count</option>
              <option value="bitrate">Lowest bitrate</option>
            </select>
          </label>
          <div className="view-switch">
            {(
              [
                ["grid", LayoutGrid],
                ["list", List],
                ["table", Table2],
              ] as const
            ).map(([v, I]) => (
              <button
                key={v}
                aria-label={v + " view"}
                aria-pressed={view === v}
                onClick={() => setView(v)}
              >
                <I size={17} />
              </button>
            ))}
          </div>
        </div>
      </div>
      {kind === "search" && (
        <input
          className="field search-inline"
          aria-label="Search terms"
          placeholder="Search titles"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />
      )}
      {filters && (
        <div className="filter-panel">
          <div className="filter-title">
            <strong>Filter titles</strong>
            <button
              className="icon-btn"
              aria-label="Close filters"
              onClick={() => setFilters(false)}
            >
              <X size={17} />
            </button>
          </div>
          <div className="filter-fields">
            <label>
              Genre
              <select value={genre} onChange={(e) => setGenre(e.target.value)}>
                <option value="">Any genre</option>
                {genres.map((g) => (
                  <option key={g}>{g}</option>
                ))}
              </select>
            </label>
            <label>
              Resolution
              <select
                value={resolution}
                onChange={(e) => setResolution(e.target.value)}
              >
                <option value="">Any resolution</option>
                {[
                  ...new Set(base.map((i) => i.resolution).filter(Boolean)),
                ].map((g) => (
                  <option key={g}>{g}</option>
                ))}
              </select>
            </label>
            <label>
              Stars
              <select value={star} onChange={(e) => setStar(e.target.value)}>
                <option value="">Any</option>
                <option value="yes">Has stars</option>
                <option value="no">No stars</option>
              </select>
            </label>
            <label>
              Minimum size (GB)
              <input
                type="number"
                min="0"
                value={min}
                onChange={(e) => setMin(e.target.value)}
                placeholder="Any size"
              />
            </label>
            <label>
              Series status
              <select
                value={completion}
                onChange={(e) => setCompletion(e.target.value)}
              >
                <option value="">Any status</option>
                <option value="complete">Completed</option>
                <option value="ongoing">Ongoing</option>
              </select>
            </label>
            <label>
              Release year
              <input
                type="number"
                value={year}
                onChange={(e) => setYear(e.target.value)}
                placeholder="Any year"
              />
            </label>
            <label>
              Requester
              <select
                value={requester}
                onChange={(e) => setRequester(e.target.value)}
              >
                <option value="">Any requester</option>
                {[
                  ...new Set(
                    base
                      .map((i) => i.requester)
                      .filter((x): x is string => !!x),
                  ),
                ].map((x) => (
                  <option key={x}>{x}</option>
                ))}
              </select>
            </label>
            <label>
              Maximum size (GB)
              <input
                type="number"
                min="0"
                value={max}
                onChange={(e) => setMax(e.target.value)}
                placeholder="Any size"
              />
            </label>
            <label>
              Added since
              <input
                type="date"
                value={added}
                onChange={(e) => setAdded(e.target.value)}
              />
            </label>
            <label className="checkbox-label">
              <input
                type="checkbox"
                checked={duplicates}
                onChange={(e) => setDuplicates(e.target.checked)}
              />{" "}
              Duplicate versions
            </label>
            <label className="checkbox-label">
              <input
                type="checkbox"
                checked={lowBitrate}
                onChange={(e) => setLowBitrate(e.target.checked)}
              />{" "}
              Low bitrate
            </label>
            <label>
              Manager coverage
              <select
                value={managed}
                onChange={(e) => setManaged(e.target.value)}
              >
                <option value="">Any coverage</option>
                <option value="yes">Managed</option>
                <option value="no">Unmanaged</option>
              </select>
            </label>
          </div>
          <button
            className="text-link"
            onClick={() => {
              setGenre("");
              setResolution("");
              setStar("");
              setMin("");
              setCompletion("");
              setManaged("");
              setYear("");
              setRequester("");
              setMax("");
              setAdded("");
              setDuplicates(false);
              setLowBitrate(false);
            }}
          >
            Reset filters
          </button>
        </div>
      )}
      {results.length === 0 ? (
        <div className="empty">
          <Search size={26} />
          <h2>No matching titles</h2>
          <p>Try another search or adjust your filters.</p>
        </div>
      ) : view === "grid" ? (
        <div className="poster-grid">
          {results.map((i) => (
            <Poster key={i.id} item={i} selectMode={select} />
          ))}
        </div>
      ) : (
        <div className={"item-list " + (view === "table" ? "compact" : "")}>
          {view === "table" && (
            <div className="table-head">
              <span>Title</span>
              <span>Year</span>
              <span>Size</span>
              <span>Files</span>
            </div>
          )}
          {results.map((i) => (
            <div className="list-item" key={i.id}>
              <Link to={"/item/" + i.id} className="list-title">
                {view === "list" && (
                  <div className="mini-art">
                    <Artwork title={i.title} />
                  </div>
                )}
                <span>
                  <strong>{i.title}</strong>
                  {view === "list" && (
                    <small>
                      {i.type} · {i.year} · {i.genres?.join(", ")}
                    </small>
                  )}
                </span>
              </Link>
              <span>{view === "table" ? i.year : bytes(i.bytes)}</span>
              {view === "table" && (
                <>
                  <span>{bytes(i.bytes)}</span>
                  <span>{i.files}</span>
                </>
              )}
              <button
                className="icon-btn"
                aria-label={"Select " + i.title}
                onClick={() => toggle(i.id)}
              >
                {selected.has(i.id) ? <Check size={17} /> : <Plus size={17} />}
              </button>
            </div>
          ))}
        </div>
      )}
    </>
  );
}
function Dialog({
  title,
  children,
  onClose,
}: {
  title: string;
  children: React.ReactNode;
  onClose: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = React.useId();
  useEffect(() => {
    const d = ref.current;
    d?.showModal();
    return () => {
      d?.close();
    };
  }, []);
  return (
    <dialog
      ref={ref}
      className="dialog"
      aria-labelledby={titleId}
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div className="dialog-head">
        <h2 id={titleId}>{title}</h2>
        <button
          className="icon-btn"
          aria-label="Close dialog"
          onClick={onClose}
        >
          <X size={20} />
        </button>
      </div>
      {children}
    </dialog>
  );
}
function ReviewDialog({
  preview,
  production = false,
  executionEnabled = false,
  approving = false,
  onClose,
  onConfirm,
}: {
  preview: Preview;
  production?: boolean;
  executionEnabled?: boolean;
  approving?: boolean;
  onClose: () => void;
  onConfirm: (phrase: string, large: boolean) => Promise<void>;
}) {
  const [phrase, setPhrase] = useState(""),
    [large, setLarge] = useState(false),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const expected =
    preview.required === "title"
      ? preview.items[0]?.title
      : preview.required === "DELETE"
        ? "DELETE"
        : "";
  return (
    <Dialog title={approving ? "Review removal request" : production ? "Prepare removal request" : "Review removal"} onClose={onClose}>
      <div className="dialog-body">
        <div className="warning-box">
          <AlertTriangle size={20} />
          <span>
            {production
              ? approving
                ? "Approval starts a 60-second undo window. After it ends, the selected media may be permanently deleted. Storage savings are not guaranteed."
                : "Members have 24 hours to save this selection. An admin or owner can then approve removal and start the 60-second undo window. Approved media may then be permanently deleted."
              : "Anyone with access can cancel for 60 seconds. After that, eligible files are permanently removed."}
          </span>
        </div>
        <div className="review-items">
          {preview.items.map((i) => (
            <div key={i.id}>
              <strong>
                {i.title} {i.year ? `(${i.year})` : ""}
                {production && <small className="review-type"> · {i.type}</small>}
              </strong>
              <span>{bytes(i.bytes)}</span>
            </div>
          ))}
        </div>
        {production && preview.items.filter((i) => !!i.keepBy?.length).map((i) => (
          <p key={i.id} className="review-warning">
            <AlertTriangle size={15} /> {i.title} is marked to keep by {i.keepBy?.map((p) => p.name).join(", ")}.
          </p>
        ))}
        <div className="review-stats">
          <span>
            <strong>{preview.files}</strong>{" "}
            {preview.files === 1 ? "file" : "files"}
          </span>
          <span>
            <strong>{bytes(preview.bytes)}</strong> logical size
          </span>
          {!production && <span>
            <strong>{preview.remaining}</strong> daily files remaining
          </span>}
        </div>
        {production && preview.mode && (
          <p className="subtle">Scope · {preview.mode === "stop" ? "Files and stop future downloads" : "Files only"}</p>
        )}
        {production && preview.bytes > 2e12 && (
          <p className="error" role="alert">This request exceeds the 2 TB limit per approval. Reduce the selection before approving.</p>
        )}
        {preview.warnings?.map((w, i) => (
          <p key={i} className="review-warning">
            <AlertTriangle size={15} />
            {w}
          </p>
        ))}
        {expected && (
          <label className="field-label">
            Type <strong>{expected}</strong> to confirm
            <input
              className="field"
              value={phrase}
              onChange={(e) => setPhrase(e.target.value)}
              autoComplete="off"
            />
          </label>
        )}
        {preview.large && (
          <label className="checkbox-label">
            <input
              type="checkbox"
              checked={large}
              onChange={(e) => setLarge(e.target.checked)}
            />{" "}
              {production
                ? "I understand the scope and logical size of this removal."
                : "I understand this removal exceeds 250 GB."}
          </label>
        )}
        {error && (
          <p role="alert" className="error">
            {error}
          </p>
        )}
        {production && approving && !executionEnabled && (
          <p className="error" role="alert">Execution is unavailable. Approval is disabled until the removal service is activated.</p>
        )}
      </div>
      <div className="dialog-actions">
        <button className="outline-btn" onClick={onClose}>
          Cancel
        </button>
        <button
          className="danger-btn"
          disabled={
            busy || (production && approving && (!executionEnabled || preview.bytes > 2e12)) ||
            (!!expected && phrase !== expected) ||
            (preview.large && !large)
          }
          onClick={async () => {
            setBusy(true);
            try {
              await onConfirm(phrase, large);
            } catch (e) {
              setError((e as Error).message);
            } finally {
              setBusy(false);
            }
          }}
        >
          {busy ? "Checking files…" : approving ? "Approve removal" : production ? "Submit request for review" : "Start 60-second window"}
        </button>
      </div>
    </Dialog>
  );
}
function Detail() {
  const { id } = useParams(),
    { items, user, review, refresh, notify } = useApp(),
    navigate = useNavigate();
  const item = items.find(
      (i) => i.id === id || i.versions?.some((v) => v.id === id),
    ),
    [mode, setMode] = useState<"files" | "stop">("files"),
    [version, setVersion] = useState(""),
    [scope, setScope] = useState("item"),
    [busy, setBusy] = useState(false);
  useEffect(() => {
    setMode(item?.type === "series" ? "stop" : "files");
    setVersion("");
    setScope("item");
  }, [id, item?.type]);
  if (!item)
    return (
      <div className="empty">
        <h2>Title unavailable</h2>
        <Link to="/">Return home</Link>
      </div>
    );
  const children = items.filter((i) => i.parentId === item.id),
    related = items.filter((i) => i.parentId === item.id || i.id === item.id);
  const star = !!item.stars?.some((s) => s.id === user.id);
  const parent = items.find((i) => i.id === item.parentId);
  const completedSeason =
    item.type === "episode" &&
    parent?.type === "season" &&
    parent.completed === true
      ? parent
      : undefined;
  const airing =
    ((item.type === "series" || item.type === "season") &&
      item.completed !== true) ||
    (item.type === "episode" && parent?.completed !== true);
  const actionId =
    version ||
    (scope === "season" && completedSeason ? completedSeason.id : item.id);
  return (
    <>
      <button className="back-link" onClick={() => navigate(-1)}>
        <ChevronLeft size={17} /> Back to library
      </button>
      <section className="detail-hero">
        <div className="detail-back">
          <Artwork title={item.title} wide />
        </div>
        <div className="detail-overlay" />
        <div className="detail-content">
          <div className="detail-poster">
            <Artwork title={item.title} />
          </div>
          <div className="detail-info">
            <div className="eyebrow">
              <Film size={15} /> {item.type.toUpperCase()}
            </div>
            <h1>{item.title}</h1>
            <div className="detail-meta">
              <span>{item.year}</span>
              {item.runtime && <span>{item.runtime} min</span>}
              <span>{item.resolution || "Unknown resolution"}</span>
              {item.imdbRating && (
                <span className="rating">★ {item.imdbRating} IMDb</span>
              )}
            </div>
            <p>{item.summary}</p>
            <div className="genre-tags">
              {item.genres?.map((g) => (
                <span key={g}>{g}</span>
              ))}
            </div>
            <div className="detail-actions">
              <button
                className="primary-btn"
                disabled={busy}
                onClick={async () => {
                  setBusy(true);
                  try {
                    await api("/star", { id: item.id, starred: !star });
                    refresh();
                    notify(
                      star ? "Removed from your stars" : "Added to your stars",
                    );
                  } catch (e) {
                    notify((e as Error).message);
                  } finally {
                    setBusy(false);
                  }
                }}
              >
                <Star size={17} fill={star ? "currentColor" : "none"} />{" "}
                {star ? "Starred" : "Star"}
              </button>
              <button
                className="danger-btn"
                disabled={!!item.blocked || !item.managed}
                onClick={() => review([actionId], mode)}
              >
                <Trash2 size={17} /> Delete
              </button>
              {externalUrl(item.plexUrl) && (
                <a
                  className="outline-btn"
                  href={externalUrl(item.plexUrl)}
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  Open in Plex <ArrowUpRight size={15} />
                </a>
              )}
              {externalUrl(item.overseerrUrl) && (
                <a
                  className="outline-btn"
                  href={externalUrl(item.overseerrUrl)}
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  Open in Overseerr <ArrowUpRight size={15} />
                </a>
              )}
            </div>
          </div>
        </div>
      </section>
      {item.blocked && (
        <div className="warning-box">
          <AlertTriangle size={19} />
          <span>{item.blocked} · Removal is unavailable.</span>
          <button
            className="outline-btn"
            onClick={async () => {
              try {
                await api("/review", { id: item.id });
                notify("Sent for owner review");
              } catch (e) {
                notify((e as Error).message);
              }
            }}
          >
            Flag for review
          </button>
        </div>
      )}
      <div className="detail-panels">
        <section className="panel">
          <h2>Media information</h2>
          <dl className="facts">
            {[
              ["Size", bytes(item.bytes)],
              ["Files", String(item.files)],
              ["Resolution", item.resolution || "Unknown"],
              ["Codec", item.codec || "Unknown"],
              ["Bitrate", item.bitrate ? item.bitrate + " kbps" : "Unknown"],
              ["Audio", item.audio?.join(", ") || "Unknown"],
              ["Languages", item.languages?.join(", ") || "Unknown"],
              ["Added", item.addedAt ? date(item.addedAt) : "Unknown"],
              ["Requester", item.requester || "Unknown"],
              ["Monitoring", item.monitoring ? "On" : "Off"],
              [
                "TMDB rating",
                item.tmdbRating ? String(item.tmdbRating) : "Unknown",
              ],
            ].map(([k, v]) => (
              <div key={k}>
                <dt>{k}</dt>
                <dd>{v}</dd>
              </div>
            ))}
          </dl>
        </section>
        <section className="panel">
          <h2>Removal options</h2>
          <p className="subtle">
            Choose the scope carefully. Removed files cannot be restored here.
          </p>
          {item.versions && item.versions.length > 1 && (
            <label className="field-label">
              Version
              <select
                className="field"
                value={version}
                onChange={(e) => {
                  setVersion(e.target.value);
                  setMode("files");
                }}
              >
                <option value="">All versions</option>
                {item.versions.map((v) => (
                  <option key={v.id} value={v.id}>
                    {v.label} · {bytes(v.bytes)}
                  </option>
                ))}
              </select>
            </label>
          )}
          {completedSeason && (
            <div className="scope-box">
              <strong>Completed season</strong>
              <p className="subtle">
                Complete seasons can be easier to find again. Choose the scope
                to remove.
              </p>
              <label className="radio-label">
                <input
                  type="radio"
                  checked={scope === "item"}
                  onChange={() => setScope("item")}
                />{" "}
                This episode only
              </label>
              <label className="radio-label">
                <input
                  type="radio"
                  checked={scope === "season"}
                  onChange={() => setScope("season")}
                />{" "}
                Entire season · {count(parent?.files || 0, "file")} ·{" "}
                {bytes(parent?.bytes)}
              </label>
            </div>
          )}
          {airing && (
            <div className="warning-box">
              <AlertTriangle size={18} />
              <span>
                This season or series may still be airing. Stopping downloads
                can affect future episodes.
              </span>
            </div>
          )}
          {item.type !== "series" && (
            <>
              <label className="radio-label">
                <input
                  type="radio"
                  checked={mode === "files"}
                  onChange={() => setMode("files")}
                />{" "}
                Delete files only
              </label>
              <p className="option-note">
                Keep existing monitoring. Automatic replacement may be possible.
              </p>
            </>
          )}
          {item.type === "series" ? (
            <p className="option-note">
              Whole series removal stops future seasons and removes the series
              record.
            </p>
          ) : (
            <>
              <label className="radio-label">
                <input
                  type="radio"
                  disabled={!!version}
                  checked={mode === "stop"}
                  onChange={() => setMode("stop")}
                />{" "}
                Delete and stop future downloads
              </label>
              <p className="option-note">
                Stop monitoring the selected scope. Future requests may still be
                possible.
              </p>
            </>
          )}
          <hr />
          <h3>Stars</h3>
          <p className="subtle">
            {related
              .flatMap((i) => i.stars || [])
              .map((s) => s.name)
              .filter((v, i, a) => a.indexOf(v) === i)
              .join(", ") || "No members have starred this title."}
          </p>
        </section>
      </div>
      {children.length > 0 && (
        <section className="children">
          <h2>{item.type === "series" ? "Seasons" : "Episodes"}</h2>
          {children.map((c) => (
            <details key={c.id} className="child-row">
              <summary>
                <span>
                  <strong>{c.title}</strong>
                  <small>
                    {count(c.files, "file")} · {bytes(c.bytes)}
                  </small>
                </span>
                <ChevronDown size={18} />
              </summary>
              <div className="child-content">
                <Link className="outline-btn" to={"/item/" + c.id}>
                  View details <ArrowRight size={16} />
                </Link>
                {items
                  .filter((e) => e.parentId === c.id)
                  .map((e) => (
                    <Link
                      key={e.id}
                      className="episode-link"
                      to={"/item/" + e.id}
                    >
                      {e.title}
                      <span>
                        {bytes(e.bytes)} <ChevronRight size={15} />
                      </span>
                    </Link>
                  ))}
              </div>
            </details>
          ))}
        </section>
      )}
    </>
  );
}
function Pending({ job }: { job: Job }) {
  const [now, setNow] = useState(Date.now()),
    { refresh, notify } = useApp(),
    [busy, setBusy] = useState(false);
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, []);
  const left = Math.max(
    0,
    Math.ceil((new Date(job.deadline).getTime() - now) / 1000),
  );
  return (
    <div className="pending">
      <div className="pending-icon">
        <Clock3 size={21} />
      </div>
      <div>
        <strong>Removal pending · {left}s remaining</strong>
        <p>
          {job.actor} · {job.items.map((i) => i.title).join(", ")} ·{" "}
          {bytes(job.bytes)}
        </p>
      </div>
      <button
        className="outline-btn"
        disabled={busy}
        onClick={async () => {
          setBusy(true);
          try {
            await api("/cancel", { id: job.id });
            refresh();
            notify("Removal cancelled");
          } catch (e) {
            notify((e as Error).message);
          } finally {
            setBusy(false);
          }
        }}
      >
        Cancel
      </button>
    </div>
  );
}
function ActivityPage() {
  const { data, isLoading } = useQuery({
    queryKey: ["activity"],
    queryFn: () => api<{ jobs: Job[] }>("/activity"),
    refetchInterval: 3000,
  });
  const jobs = data?.jobs || [];
  return (
    <>
      <PageHead
        title="Activity"
        sub="Shared removal history from the last 30 days."
      />
      {jobs
        .filter((j) => j.status === "pending")
        .map((j) => (
          <Pending key={j.id} job={j} />
        ))}
      <section className="panel activity-panel">
        <h2>Recent activity</h2>
        {isLoading ? (
          <p>Loading activity…</p>
        ) : jobs.length === 0 ? (
          <div className="empty">
            <Activity size={28} />
            <h3>No activity yet</h3>
            <p>Confirmed removals will appear here for approved members.</p>
          </div>
        ) : (
          jobs
            .filter((j) => j.status !== "pending")
            .map((j) => (
              <div className="activity-row" key={j.id}>
                <div className="activity-symbol">
                  <Trash2 size={18} />
                </div>
                <div>
                  <strong>{j.items.map((i) => i.title).join(", ")}</strong>
                  <small>
                    {j.actor} · {time(j.deadline)} · {count(j.files, "file")} ·{" "}
                    {bytes(j.bytes)}
                  </small>
                </div>
                <span
                  className={
                    "status " + (j.status === "complete" ? "success" : "")
                  }
                >
                  {j.status.replaceAll("_", " ")}
                </span>
              </div>
            ))
        )}
      </section>
    </>
  );
}
function PlexActivityPage() {
  const { user, notify } = useApp();
  const qc = useQueryClient();
  const key = ["removals", user.id];
  const history = useQuery({ queryKey: key, queryFn: getRemovalHistory, refetchInterval: 3000 });
  const [busy, setBusy] = useState(false);
  const [reviewing, setReviewing] = useState<{ job: Job; preview: Preview } | null>(null);
  const [rejecting, setRejecting] = useState<Job | null>(null);
  const refresh = async () => { await qc.invalidateQueries({ queryKey: key }); };
  async function action(path: string, body: unknown, message: string) {
    if (busy) return;
    setBusy(true);
    try {
      await api(path, body);
      setRejecting(null);
      await refresh();
      notify(message);
    } catch (e) {
      notify((e as Error).message);
      await refresh();
    } finally { setBusy(false); }
  }
  const [loadingJob,setLoadingJob]=useState("");
  async function reviewJob(job: Job) {
    if (busy) return;
    setBusy(true);
    try {
      setLoadingJob(job.id);
      const preview = await api<Preview>("/removals/review", { id: job.id });
      if (typeof preview.dryRun !== "boolean") throw new Error("Removal review unavailable");
      setReviewing({ job, preview });
    } catch (e) { notify((e as Error).message); await refresh(); }
    finally { setLoadingJob(""); setBusy(false); }
  }
  const jobs = history.data?.jobs || [];
  const queue = (history.data?.queue || []).filter((j) => j.status === "awaiting_review");
  const held = (j: Job) => j.status === "awaiting_review" && !!j.reviewAfter && Date.parse(j.reviewAfter) > Date.now();
  const label = (j: Job) => ({
    awaiting_review: "Awaiting review",
    pending: "Approved · undo available",
    cancelled: "Cancelled",
    withdrawn: "Withdrawn",
    rejected: "Rejected",
    executing: "Executing",
    complete: "Completed",
    partial: "Partially completed",
    uncertain: "Outcome uncertain",
    blocked: "Blocked",
  } as Record<string, string>)[j.status] || j.status.replaceAll("_", " ");
  return (
    <>
      <PageHead title="Activity" sub="Track your removal requests and review the queue when authorized." />
      <div className="warning-box"><ShieldCheck size={20} /><p>Members have 24 hours to save titles before an admin or owner can approve removal. Approval starts a 60-second undo window before permanent removal.</p></div>
      {history.data?.executionEnabled === false && (
        <div className="access-note"><LockKeyhole size={20} /><p>Execution is unavailable. Requests can be submitted, and approval remains disabled until the removal service is activated.</p></div>
      )}
      {history.isLoading ? <p className="loading">Loading activity…</p> : history.isError ? (
        <section className="panel" role="alert">
          <h2>Activity unavailable</h2>
          <button className="outline-btn" onClick={() => void history.refetch()}>Retry</button>
        </section>
      ) : (
        <>
          {history.data?.canReview && (
            <section className="panel activity-panel">
              <div className="section-head"><h2>Review queue</h2><span className="status">{count(queue.length, "request")}</span></div>
              {queue.length ? queue.map((j) => (
                <div className="activity-row review-queue-row" key={j.id}>
                  <div className="activity-symbol"><ShieldCheck size={18} /></div>
                  <div><strong>{j.items.map((i) => i.title).join(", ")}</strong>
                    <small>{j.actor} · {count(j.files, "file")} · {bytes(j.bytes)}{held(j) && " · Review after " + time(j.reviewAfter!)}</small></div>
                  <div className="recommend-controls">
                    <button className="primary-btn" disabled={busy || held(j)} onClick={() => void reviewJob(j)}>{loadingJob===j.id?"Checking files…":j.own && user.owner ? "Review my request" : "Review"}</button>
                    <button className="outline-btn" disabled={busy} onClick={() => setRejecting(j)}>Reject</button>
                  </div>
                </div>
              )) : <p className="subtle">No requests awaiting your review.</p>}
            </section>
          )}
          <section className="panel activity-panel">
            <h2>My requests</h2>
            {jobs.length ? jobs.map((j) => (
              <div className="activity-row review-queue-row" key={j.id}>
                <div className="activity-symbol"><Activity size={18} /></div>
                <div>
                  <strong>{j.items.map((i) => i.title).join(", ")}</strong>
                  <small>{count(j.files, "file")} · {bytes(j.bytes)}{held(j) ? " · Review after " + time(j.reviewAfter!) : j.status === "pending" ? " · Hold ends " + time(j.deadline) : ""}</small>
                </div>
                <span className={"status " + (j.status === "complete" ? "success" : "")}>{label(j)}</span>
                {["awaiting_review", "pending"].includes(j.status) && (
                  <button className="outline-btn" disabled={busy} onClick={() => void action("/removals/cancel", { id: j.id }, j.status === "awaiting_review" ? "Request withdrawn" : "Removal cancelled")}>
                    {j.status === "awaiting_review" ? "Withdraw" : "Cancel"}
                  </button>
                )}
              </div>
            )) : <p className="subtle">Your submitted requests will appear here.</p>}
          </section>
        </>
      )}
      {reviewing && (
        <ReviewDialog key={reviewing.preview.id} preview={reviewing.preview} production approving
          executionEnabled={history.data?.executionEnabled === true && reviewing.preview.dryRun === false}
          onClose={() => setReviewing(null)}
          onConfirm={async (phrase, large) => {
            const result = await api<Job>("/removals/approve", { id: reviewing.job.id, reviewId: reviewing.preview.id, phrase, large });
            if (result.dryRun !== false) throw new Error("Removal approval unavailable");
            setReviewing(null);
            await refresh();
            notify("Removal approved. The 60-second undo window has started.");
          }} />
      )}
      {rejecting && (
        <Dialog title="Reject removal request" onClose={() => setRejecting(null)}>
          <div className="dialog-body"><p>Reject the request from {rejecting.actor} for {rejecting.items.map((i) => i.title).join(", ")}?</p></div>
          <div className="dialog-actions">
            <button className="outline-btn" onClick={() => setRejecting(null)}>Cancel</button>
            <button className="danger-btn" disabled={busy} onClick={() => void action("/removals/reject", { id: rejecting.id }, "Request rejected")}>Confirm rejection</button>
          </div>
        </Dialog>
      )}
    </>
  );
}
function StoragePage() {
  const { data } = useQuery({
    queryKey: ["storage"],
    queryFn: () => api<Storage>("/storage"),
  });
  return (
    <>
      <PageHead
        title="Storage"
        sub="Capacity and logical media usage across the shared library."
      />
      {data && (
        <>
          <StorageStrip st={data} />
          <div className="metric-grid">
            {[
              ["Array capacity", bytes(data.capacity)],
              ["Used space", bytes(data.used)],
              ["Free space", bytes(data.free)],
              ["Logical library size", bytes(data.logical)],
              ["Pending removal", bytes(data.pending)],
              ["Verified space reclaimed", bytes(data.reclaimed)],
            ].map(([k, v]) => (
              <div className="panel metric" key={k}>
                <span>{k}</span>
                <strong>{v}</strong>
              </div>
            ))}
          </div>
          <p className="subtle">
            Measured {time(data.measuredAt)}. Logical size can differ from
            physical savings, especially for hard-linked files.
          </p>
        </>
      )}
    </>
  );
}
async function forgetSession(qc: QueryClient) {
  await qc.cancelQueries();
  const session = qc.getQueryData<Session>(["session"]);
  qc.removeQueries({ predicate: (q) => q.queryKey[0] !== "session" });
  if (session) qc.setQueryData(["session"], { ...session, user: null });
}
function Profile() {
  const { user, notify, demo, memberManagement } = useApp(),
    qc = useQueryClient(),
    navigate = useNavigate();
  return (
    <>
      <PageHead title="Profile" sub="Your account and workspace settings." />
      <section className="panel profile-panel">
        <span className="avatar big">{user.name[0]}</span>
        <div>
          <h2>{user.name}</h2>
          <p className="subtle">
            {user.owner ? "Workspace owner" : "Approved member"}
          </p>
        </div>
        <button
          className="outline-btn"
          onClick={async () => {
            try {
              await api("/logout", {});
              await forgetSession(qc);
              if (!demo) {
                window.location.replace("/");
                return;
              }
              navigate("/");
              await qc.invalidateQueries({ queryKey: ["session"] });
            } catch (e) {
              notify((e as Error).message);
            }
          }}
        >
          <LogOut size={17} /> Sign out
        </button>
      </section>
      <div className="profile-links">
        {!demo && user.owner && memberManagement && (
          <Link to="/access" className="outline-btn">
            <ShieldCheck size={17} /> Manage access
          </Link>
        )}
        {demo && (
          <>
            <Link to="/storage" className="outline-btn">
              <HardDrive size={17} /> Storage
            </Link>
            {user.owner && (
              <Link to="/admin" className="outline-btn">
                <ShieldCheck size={17} /> Administration
              </Link>
            )}
          </>
        )}
      </div>
      {demo && <FixtureSwitch />}
    </>
  );
}
function FixtureSwitch() {
  const { data } = useQuery({
    queryKey: ["session"],
    queryFn: () => api<Session>("/session"),
  });
  const qc = useQueryClient(),
    navigate = useNavigate();
  return (
    <section className="panel fixture-panel">
      <h2>Fixture accounts</h2>
      <p className="subtle">
        Switch synthetic accounts to explore access and approval states.
      </p>
      <div className="fixture-buttons">
        {data?.users?.map((u) => (
          <button
            key={u.id}
            className="outline-btn"
            onClick={async () => {
              await api("/login", { id: u.id });
              qc.clear();
              navigate("/");
              await qc.invalidateQueries();
            }}
          >
            {u.name}
          </button>
        ))}
      </div>
    </section>
  );
}
type Health = { name: string; status: string; detail: string };
type MemberAccess = {
  id: string;
  name: string;
  status: "pending" | "approved" | "revoked" | "available";
  deletionAdmin?: boolean;
};
type MembersData = { members: MemberAccess[]; requests: MemberAccess[] };
function PlexAccessPage() {
  const { user, notify } = useApp();
  const qc = useQueryClient();
  const key = ["plex-members", user.id];
  const members = useQuery({
    queryKey: key,
    queryFn: () => api<MembersData>("/members"),
    retry: false,
  });
  const [busy, setBusy] = useState<string | null>(null);
  const [confirmId, setConfirmId] = useState<string | null>(null);
  async function importMembers() {
    if (busy) return;
    setBusy("import");
    try {
      const result = await api<{ imported: number }>("/members/import", {});
      await qc.invalidateQueries({ queryKey: key });
      notify(count(result.imported, "Plex member") + " imported for review");
    } catch (e) {
      notify((e as Error).message);
    } finally {
      setBusy(null);
    }
  }
  async function change(member: MemberAccess, action: "approve" | "revoke") {
    if (busy) return;
    setBusy(member.id);
    try {
      await api("/members/" + action, { id: member.id });
      setConfirmId(null);
      await qc.invalidateQueries({ queryKey: key });
      notify(action === "approve" ? "Access approved" : "Access revoked");
    } catch (e) {
      notify((e as Error).message);
      await qc.invalidateQueries({ queryKey: key });
    } finally {
      setBusy(null);
    }
  }
  async function changeRole(member: MemberAccess) {
    if (busy) return;
    setBusy(member.id);
    try {
      await api("/members/role", { id: member.id, deletionAdmin: !member.deletionAdmin });
      await qc.invalidateQueries({ queryKey: key });
      notify(member.deletionAdmin ? "Deletion admin role removed" : "Deletion admin role granted");
    } catch (e) {
      notify((e as Error).message);
      await qc.invalidateQueries({ queryKey: key });
    } finally {
      setBusy(null);
    }
  }
  const data = members.isError ? undefined : members.data;
  return (
    <>
      <PageHead
        title="Manage access"
        sub="Review requests and manage access for verified Plex members."
      >
        <div className="recommend-controls">
        <button className="primary-btn" disabled={!!busy} onClick={() => void importMembers()}>
          {busy === "import" ? "Importing…" : "Import Plex users"}
        </button>
        <button
          className="outline-btn"
          disabled={members.isFetching || !!busy}
          onClick={() => void members.refetch()}
        >
          Refresh
        </button>
        </div>
      </PageHead>
      <div className="access-note">
        <ShieldCheck size={21} />
        <p>Members must have current Plex access to this server. Only the owner can manage access.</p>
      </div>
      {members.isLoading && <p className="loading">Loading access list…</p>}
      {members.isError && (
        <section className="panel" role="alert">
          <h2>Access list unavailable</h2>
          <p className="subtle">Check your owner access and try again.</p>
          <button className="outline-btn" onClick={() => void members.refetch()}>Retry</button>
        </section>
      )}
      {data && (
        <>
          <section className="panel access-panel">
            <div className="section-head">
              <h2>Access requests</h2>
              <span className="status">{count(data.requests.length, "pending request")}</span>
            </div>
            {data.requests.length ? data.requests.map((member) => (
              <div className="admin-row access-row" key={member.id}>
                <div className="access-person">
                  <span className="avatar">{member.name.slice(0, 1)}</span>
                  <div><strong>{member.name}</strong><small>Verified Plex member</small></div>
                </div>
                <button className="primary-btn" disabled={!!busy}
                  onClick={() => void change(member, "approve")}>
                  {busy === member.id ? "Approving…" : "Approve"}
                </button>
              </div>
            )) : <p className="subtle">No pending access requests.</p>}
          </section>
          <section className="panel access-panel">
            <h2>Member access</h2>
            {data.members.filter((m) => m.status !== "pending").length ?
              data.members.filter((m) => m.status !== "pending").map((member) => (
                <div className="access-entry" key={member.id}>
                  <div className="admin-row access-row">
                    <div className="access-person">
                      <span className="avatar">{member.name.slice(0, 1)}</span>
                      <div><strong>{member.name}</strong><small>{member.id === user.id ? "Owner" : member.status === "approved" ? "Approved" : member.status === "available" ? "Available" : "Revoked"}{member.deletionAdmin && member.id !== user.id ? " · Deletion admin" : ""}</small></div>
                    </div>
                    <div className="recommend-controls">
                    {member.id !== user.id && member.status === "approved" && (
                      <button className="outline-btn" disabled={!!busy} onClick={() => void changeRole(member)}>
                        {member.deletionAdmin ? "Remove deletion admin" : "Grant deletion admin"}
                      </button>
                    )}
                    {member.id === user.id ? null : member.status === "approved" ? (
                      <button className="outline-btn" disabled={!!busy}
                        onClick={() => setConfirmId(confirmId === member.id ? null : member.id)}>
                        Revoke
                      </button>
                    ) : (
                      <button className="outline-btn" disabled={!!busy}
                        onClick={() => void change(member, "approve")}>
                        {busy === member.id ? "Approving…" : "Approve"}
                      </button>
                    )}
                    </div>
                  </div>
                  {confirmId === member.id && (
                    <div className="access-confirm" role="group" aria-label={"Confirm revoking access for " + member.name}>
                      <p>Revoke workspace access for {member.name}?</p>
                      <div>
                        <button className="outline-btn" disabled={!!busy} onClick={() => setConfirmId(null)}>Cancel</button>
                        <button className="danger-btn" disabled={!!busy} onClick={() => void change(member, "revoke")}>
                          {busy === member.id ? "Revoking…" : "Confirm revoke"}
                        </button>
                      </div>
                    </div>
                  )}
                </div>
              )) : <p className="subtle">No member access decisions yet.</p>}
          </section>
        </>
      )}
    </>
  );
}
type AdminData = {
  users: User[];
  requests: User[];
  reviews: Item[];
  frozen: boolean;
  health: Health[];
};
function AdminPage() {
  const { notify, refresh } = useApp();
  const { data } = useQuery({
    queryKey: ["admin"],
    queryFn: () => api<AdminData>("/admin"),
  });
  async function change(path: string, body: unknown) {
    try {
      await api(path, body);
      refresh();
      notify("Administration updated");
    } catch (e) {
      notify((e as Error).message);
    }
  }
  return (
    <>
      <PageHead
        title="Administration"
        sub="Manage access, reviews and service health."
      />
      {data && (
        <>
          <section className="panel">
            <div className="section-head">
              <div>
                <h2>Write controls</h2>
                <p className="subtle">
                  {data.frozen
                    ? "Writes are frozen."
                    : "Writes are enabled for eligible actions."}
                </p>
              </div>
              <button
                className={data.frozen ? "primary-btn" : "danger-btn"}
                onClick={() =>
                  change("/admin/freeze", { frozen: !data.frozen })
                }
              >
                {data.frozen ? "Enable writes" : "Freeze writes"}
              </button>
            </div>
          </section>
          <section className="panel">
            <h2>Service health</h2>
            <div className="health-grid">
              {data.health?.map((h) => (
                <div key={h.name}>
                  <strong>{h.name}</strong>
                  <span className="status">{h.status}</span>
                  <small>{h.detail}</small>
                </div>
              ))}
            </div>
          </section>
          <section className="panel">
            <h2>Access checklist</h2>
            {data.users.map((u) => (
              <div className="admin-row" key={u.id}>
                <div>
                  <strong>{u.name}</strong>
                  <small>
                    {u.eligible ? "Eligible" : "Not eligible"} ·{" "}
                    {u.approved ? "Approved" : "Not approved"}
                  </small>
                </div>
                <button
                  disabled={!u.eligible || u.owner}
                  className="outline-btn"
                  onClick={() =>
                    change("/admin/access", { id: u.id, approved: !u.approved })
                  }
                >
                  {u.approved ? "Revoke" : "Approve"}
                </button>
              </div>
            ))}
          </section>
          <section className="panel">
            <h2>Access requests</h2>
            {data.requests?.length ? (
              data.requests.map((u) => (
                <div className="admin-row" key={u.id}>
                  <strong>{u.name}</strong>
                  <button
                    className="outline-btn"
                    onClick={() =>
                      change("/admin/access", { id: u.id, approved: true })
                    }
                  >
                    Approve
                  </button>
                </div>
              ))
            ) : (
              <p className="subtle">No pending access requests.</p>
            )}
          </section>
          <section className="panel">
            <h2>Review queue</h2>
            {data.reviews?.length ? (
              data.reviews.map((i) => (
                <Link className="episode-link" key={i.id} to={"/item/" + i.id}>
                  {i.title}
                  <ChevronRight size={16} />
                </Link>
              ))
            ) : (
              <p className="subtle">No flagged titles.</p>
            )}
          </section>
        </>
      )}
    </>
  );
}
function AccessGate({
  session,
  onLogin,
}: {
  session: Session;
  onLogin: (id: string) => Promise<void>;
}) {
  const qc = useQueryClient();
  const [message, setMessage] = useState(""),
    [busy, setBusy] = useState(false);
  const user = session.user;
  if (session.fixture !== true) {
    const real =
      session.mode === "plex" &&
      session.fixture === false &&
      (session.readOnly === true ||
       (session.readOnly === false && session.removalEnabled === true &&
        session.executionEnabled === true && session.dryRun === false));
    return (
      <main className="gate">
        <div className="gate-card">
          <div className="brand">
            <Logo />
            <span>
              <strong>Chopra Plex Purge</strong>
              <small>MEDIA WORKSPACE</small>
            </span>
          </div>
          <div className="gate-icon">
            <ShieldCheck size={28} />
          </div>
          <h1>{session.user ? "Access required" : "Sign in to Purge"}</h1>
          <p>
            {!real
              ? "Workspace configuration unavailable."
              : session.user
                ? session.user.eligible && session.memberManagement
                  ? session.user.accessRequested
                    ? "Your request is awaiting workspace owner approval."
                    : "Your Plex membership is verified. Request workspace access to browse the library."
                  : "Your account does not have access to this library. Ask the workspace owner for approval."
                : "Sign in with Plex to browse your authorized shared library."}
          </p>
          {real && !session.user && (
            <a className="primary-btn" href="/auth/start">
              Sign in with Plex
            </a>
          )}
          {real && session.user && (
            <>
              {session.memberManagement && session.user.eligible && (
                session.user.accessRequested ? (
                  <span className="access-pending"><Clock3 size={16} /> Request pending</span>
                ) : (
                  <button
                    className="primary-btn"
                    disabled={busy}
                    onClick={async () => {
                      setBusy(true);
                      setMessage("");
                      try {
                        await api("/access-request", {});
                        await qc.invalidateQueries({ queryKey: ["session"] });
                        setMessage("Access request submitted.");
                      } catch (e) {
                        setMessage((e as Error).message);
                      } finally {
                        setBusy(false);
                      }
                    }}
                  >
                    {busy ? "Submitting…" : "Request access"}
                  </button>
                )
              )}
            <button
              className="outline-btn"
              disabled={busy}
              onClick={async () => {
                try {
                  await api("/logout", {});
                  await forgetSession(qc);
                  window.location.replace("/");
                } catch (e) {
                  setMessage((e as Error).message);
                }
              }}
            >
              Sign out
            </button>
            </>
          )}
          {message && <p role="status">{message}</p>}
        </div>
      </main>
    );
  }
  return (
    <main className="gate">
      <div className="gate-card">
        <div className="brand">
          <Logo />
          <span>
            <strong>Chopra Plex Purge</strong>
            <small>MEDIA WORKSPACE</small>
          </span>
        </div>
        <div className="gate-icon">
          <ShieldCheck size={28} />
        </div>
        <h1>{user ? "Access required" : "Sign in to Purge"}</h1>
        <p>
          {user
            ? user.eligible
              ? "Your account needs owner approval before you can browse the library."
              : "Current Plex membership is required."
            : "Choose a synthetic account to explore this fixture workspace."}
        </p>
        {user?.eligible && (
          <button
            className="primary-btn"
            disabled={busy}
            onClick={async () => {
              setBusy(true);
              try {
                await api("/access/request", {});
                setMessage(
                  "Access request submitted. The owner can now approve it.",
                );
              } catch (e) {
                setMessage((e as Error).message);
              } finally {
                setBusy(false);
              }
            }}
          >
            Request access
          </button>
        )}
        {message && (
          <p role="status" className="subtle">
            {message}
          </p>
        )}
        <h3>Fixture accounts</h3>
        <div className="fixture-buttons">
          {session.users?.map((u) => (
            <button
              key={u.id}
              className="outline-btn"
              onClick={() => onLogin(u.id)}
            >
              {u.name}
            </button>
          ))}
        </div>
      </div>
    </main>
  );
}
function BulkBar({
  items,
  selected,
  clear,
  review,
}: {
  items: Item[];
  selected: Set<string>;
  clear: () => void;
  review: (mode?: string) => void;
}) {
  const { demo } = useApp();
  const [mode, setMode] = useState<"files" | "stop">("files");
  const chosen = items.filter((i) => selected.has(i.id));
  const roots = chosen.filter((i) => {
    let parent = i.parentId;
    while (parent) {
      if (selected.has(parent)) return false;
      parent = items.find((x) => x.id === parent)?.parentId;
    }
    return true;
  });
  const size = roots.reduce((n, i) => n + i.bytes, 0);
  return (
    <div className="bulk-bar">
      <div>
        <strong>{selected.size} selected</strong>
        <small>Estimated size {bytes(size)}</small>
      </div>
      {!demo && !chosen.some((i) => i.type === "series") && (
        <select className="field scope-select" aria-label="Removal scope" value={mode} onChange={(e) => setMode(e.target.value as "files" | "stop")}>
          <option value="files">Files only</option>
          <option value="stop">Files and stop future downloads</option>
        </select>
      )}
      <button className="outline-btn" onClick={clear}>
        Clear
      </button>
      <button className="primary-btn" onClick={() => review(chosen.some((i) => i.type === "series") ? "stop" : mode)}>
        Review <ArrowRight size={16} />
      </button>
    </div>
  );
}
function RemovalSummary() {
  const { user } = useApp();
  const history = useQuery({
    queryKey: ["removals", user.id],
    queryFn: getRemovalHistory,
    refetchInterval: 5000,
  });
  const jobs = history.data?.jobs || [];
  const pending = jobs.filter((j) => j.status === "pending");
  const requested = jobs.filter((j) => j.status === "awaiting_review");
  const completed = jobs.filter((j) => j.status === "complete");
  return (
    <section className="panel removal-summary" aria-label="Removal overview">
      <div className="section-head">
        <div>
          <div className="eyebrow muted-eyebrow">REMOVAL WORKSPACE</div>
          <h2>Removal overview</h2>
        </div>
        <Link className="text-link" to="/activity">View activity <ArrowRight size={16} /></Link>
      </div>
      <p className="subtle">Requests require approval. Statistics reflect your activity and logical size, which may differ from reclaimed storage.</p>
      {history.data?.executionEnabled === false && <p className="subtle">Execution is unavailable. Requests can still be submitted for review.</p>}
      {history.isError ? (
        <p role="alert" className="error">Activity unavailable. <button className="text-link" onClick={() => void history.refetch()}>Retry</button></p>
      ) : history.isLoading ? <p className="subtle">Loading activity…</p> : (
        <div className="removal-metrics">
          <div><strong>{requested.length}</strong><span>Awaiting review</span></div>
          <div><strong>{pending.length}</strong><span>Approved · undo window</span></div>
          <div><strong>{completed.length}</strong><span>Completed removals</span></div>
          <div><strong>{bytes(completed.reduce((n, j) => n + (j.bytes || 0), 0))}</strong><span>Completed logical size</span></div>
        </div>
      )}
    </section>
  );
}
async function getRemovalHistory(): Promise<RemovalHistory> {
  const data = await api<RemovalHistory>("/removals");
  if (typeof data.dryRun !== "boolean" || !Array.isArray(data.jobs))
    throw new Error("Removal history unavailable");
  return data;
}
function App() {
  const qc = useQueryClient(),
    navigate = useNavigate(),
    loc = useLocation();
  const session = useQuery({
    queryKey: ["session"],
    queryFn: () => api<Session>("/session"),
    refetchInterval: 10000,
  });
  const user = session.data?.user,
    demo = session.data?.fixture === true,
    plex =
      session.data?.fixture === false &&
      session.data?.mode === "plex" &&
      (session.data.readOnly === true ||
       (session.data.readOnly === false && session.data.removalEnabled === true &&
        session.data.executionEnabled === true && session.data.dryRun === false)),
    removalEnabled = demo || (plex && session.data?.removalEnabled === true),
    executionEnabled = plex && session.data?.executionEnabled === true && session.data?.dryRun === false,
    authorized = !session.isError && !!user?.approved && !!user?.eligible;
  useEffect(() => {
    const token = loc.hash.match(/^#review=([0-9a-f]{32})$/)?.[1];
    if (token && !authorized) sessionStorage.setItem("reviewLink", token);
  }, [loc.hash, authorized]);
  const activeIdentity = useRef<string | undefined>();
  activeIdentity.current = authorized ? user?.id : undefined;
  const [firstMovies,setFirstMovies]=useState<{owner:string;items:Item[]}|null>(null);
  useEffect(()=>{setFirstMovies(null)},[authorized,user?.id]);
  const catalog = useQuery({
    queryKey: ["catalog", user?.id],
    queryFn: async ({signal}) => {
      const owner=user?.id;
      if(plex && owner && ["/","/movies"].includes(loc.pathname) &&
         !qc.getQueryData(["catalog",owner]) && firstMovies?.owner!==owner){
        try{
          const early=await api<{items:Item[];partial?:boolean;uniqueViewers?:number|null;disk?:DiskUsage|null}>("/catalog?view=movies",undefined,signal);
          if(!early.partial)return early;
          if(!signal.aborted && activeIdentity.current===owner && early.items.length)
            setFirstMovies({owner,items:early.items});
        }catch(error){
          if(signal.aborted || (error instanceof ApiError && [401,403].includes(error.status)))throw error;
        }
      }
      const full=await api<{items:Item[];uniqueViewers?:number|null;disk?:DiskUsage|null}>("/catalog",undefined,signal);
      if(!signal.aborted && activeIdentity.current===owner)setFirstMovies(null);
      return full;
    },

    enabled: authorized && (demo || plex),
    refetchInterval: demo ? 30000 : 300000,
    retry: (attempt, error) =>
      !(error instanceof ApiError && (error.status === 401 || error.status === 403)) &&
      attempt < 2,
    retryDelay: (attempt) => Math.min(1000 * 2 ** attempt, 10000),
  });
  const storage = useQuery({
    queryKey: ["storage"],
    queryFn: () => api<Storage>("/storage"),
    enabled: authorized && demo,
    refetchInterval: 30000,
  });
  const browsingMovies = !!firstMovies && firstMovies.owner===user?.id && catalog.isLoading &&
    (["/","/movies"].includes(loc.pathname) || firstMovies.items.some(i=>loc.pathname==="/item/"+i.id));
  const items =
    catalog.isError || session.isError || !authorized
      ? []
      : catalog.data?.items || (browsingMovies ? firstMovies!.items : []);
  useEffect(() => {
    if (!session.isLoading && (!authorized || session.isError)) {
      qc.removeQueries({ predicate: (q) => q.queryKey[0] !== "session" });
    } else {
      qc.removeQueries({
        predicate: (q) =>
          q.queryKey[0] === "catalog" && q.queryKey[1] !== user?.id,
      });
    }
  }, [authorized, session.isError, session.isLoading, user?.id, qc]);
  useEffect(() => {
    if (catalog.isError) {
      setFirstMovies(null);
      qc.removeQueries({ queryKey: ["catalog", user?.id], exact: true });
    }
  }, [catalog.isError, user?.id, qc]);
  const [selected, setSelected] = useState<Set<string>>(new Set()),
    [preview, setPreview] = useState<Preview | null>(null),
    [toast, setToast] = useState("");
  const pendingPreview=useRef<AbortController|null>(null);
  const [preparing,setPreparing]=useState(false);
  function cancelPreview(){
    pendingPreview.current?.abort();
    pendingPreview.current=null;
    setPreparing(false);
  }
  useEffect(()=>{cancelPreview();},[loc.key,user?.id,authorized]);
  const toastTimer = useRef<ReturnType<typeof setTimeout>>();
  const notify = (m: string) => {
    setToast(m);
    if (toastTimer.current) clearTimeout(toastTimer.current);
    toastTimer.current = setTimeout(() => setToast(""), 4500);
  };
  const refresh = () => {
    void qc.invalidateQueries();
  };
  useEffect(() => {
    setSelected(new Set());
    setPreview(null);
  }, [user?.id, authorized]);
  useEffect(() => {
    if (!authorized || !demo || !user?.id) return;
    const events = new EventSource("/api/events");
    const changed = () => {
      void qc.invalidateQueries();
    };
    events.addEventListener("change", changed);
    return () => events.close();
  }, [authorized, demo, user?.id, qc]);
  const toggle = (id: string) =>
    setSelected((old) => {
      const n = new Set(old);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });
  const selectMany = (ids: string[]) => {
    setSelected((old) => {
      const n = new Set(old);
      if (ids.every((id) => n.has(id))) ids.forEach((id) => n.delete(id));
      else ids.forEach((id) => n.add(id));
      return n;
    });
  };
  const review = async (ids: string[], mode?: string) => {
    const requestedBy = activeIdentity.current;
    if (!requestedBy || pendingPreview.current) return;
    const controller=new AbortController();
    pendingPreview.current=controller;
    setPreparing(true);
    try {
      const chosenMode =
        mode ||
        (items.some((i) => ids.includes(i.id) && i.type === "series")
          ? "stop"
          : "files");
      const p = await api<Preview>(demo ? "/preview" : "/removals/preview", { ids, mode: chosenMode },controller.signal);
      if(controller.signal.aborted)return;
      if (!demo && typeof p.dryRun !== "boolean") throw new Error("Removal preview unavailable");
      if (activeIdentity.current === requestedBy) setPreview({ ...p, mode: p.mode || (chosenMode === "stop" ? "stop" : "files") });
    } catch (e) {
      if (!controller.signal.aborted && activeIdentity.current === requestedBy) notify((e as Error).message);
    } finally {
      if(pendingPreview.current===controller){pendingPreview.current=null;setPreparing(false)}
    }
  };
  const login = async (id: string) => {
    try {
      await api("/login", { id });
      await forgetSession(qc);
      navigate("/");
      await qc.invalidateQueries({ queryKey: ["session"] });
    } catch (e) {
      notify((e as Error).message);
    }
  };
  if (session.isLoading)
    return <div className="loading">Loading workspace…</div>;
  if (session.isError)
    return (
      <div className="loading" role="alert">
        Workspace unavailable.{" "}
        <button onClick={() => session.refetch()}>Retry</button>
      </div>
    );
  if (!demo && !plex)
    return (
      <div className="loading" role="alert">
        Workspace configuration unavailable.
      </div>
    );
  if (!authorized || !user)
    return (
      <>
        <AccessGate
          session={session.data || { user: null, users: [] }}
          onLogin={login}
        />
        {toast && (
          <div role="status" className="toast">
            {toast}
          </div>
        )}
      </>
    );
  const ctxValue = {
    user,
    demo,
    memberManagement: session.data?.memberManagement === true,
    keepEnabled: session.data?.keepEnabled === true && !demo,
    removalEnabled,
    executionEnabled,
    disk:catalog.data?.disk,
    catalogReady: !!catalog.data,
    artRevision: catalog.dataUpdatedAt,
    items,
    selected,
    toggle,
    selectMany,
    clear: () => setSelected(new Set()),
    notify,
    review,
    refresh,
  };
  return (
    <ctx.Provider value={ctxValue}>
      <div className="app-shell">
        <Sidebar user={user} demo={demo} memberManagement={ctxValue.memberManagement} keepEnabled={ctxValue.keepEnabled} removalEnabled={removalEnabled} storage={storage.data} />
        <div className="workspace">
          <Header user={user} alerts={plex && !!session.data?.notificationsEnabled} />
          <main
            className="main-content"
            key={loc.pathname.split("/")[1] || "home"}
          >
            {browsingMovies && <div className="preview-wait catalog-progress" role="status"><span aria-hidden="true"/>Movies are ready. Loading TV shows and viewing history…</div>}
            {!demo && !["/access", "/profile"].includes(loc.pathname) && catalog.isLoading && !browsingMovies ? (
              <p className="loading preview-wait" role="status"><span aria-hidden="true"/>{loc.pathname==="/movies"?"Loading movies from Plex…":"Loading library…"}</p>
            ) : !demo && !["/access", "/profile"].includes(loc.pathname) && catalog.isError ? (
              <div className="panel" role="alert">
                <h2>Library unavailable</h2>
                <p>Check your Plex access or try again.</p>
                <button
                  className="outline-btn"
                  onClick={() => catalog.refetch()}
                >
                  Retry library
                </button>
              </div>
            ) : (
              <Routes>
                <Route path="/" element={demo ? <Home /> : <PlexHome />} />
                {!demo && <Route path="/insights" element={<Insights unique={catalog.data?.uniqueViewers}/>}/> }
                <Route
                  path="/movies"
                  element={
                    demo ? (
                      <Library kind="movie" />
                    ) : (
                      <PlexLibrary kind="movie" />
                    )
                  }
                />
                <Route
                  path="/shows"
                  element={
                    demo ? (
                      <Library kind="series" />
                    ) : (
                      <PlexLibrary kind="series" />
                    )
                  }
                />
                <Route
                  path="/starred"
                  element={demo ? <Library kind="starred" /> : ctxValue.keepEnabled ? <PlexLibrary kind="starred" /> : <Link to="/" />}
                />
                <Route
                  path="/search"
                  element={
                    demo ? (
                      <Library kind="search" />
                    ) : (
                      <PlexLibrary kind="search" />
                    )
                  }
                />
                <Route
                  path="/item/:id"
                  element={demo ? <Detail /> : <PlexDetail />}
                />
                <Route
                  path="/activity"
                  element={removalEnabled ? demo ? <ActivityPage /> : <PlexActivityPage /> : <Link to="/" />}
                />
                <Route
                  path="/storage"
                  element={demo ? <StoragePage /> : <Link to="/" />}
                />
                <Route path="/profile" element={<Profile />} />
                <Route
                  path="/access"
                  element={
                    !demo && user.owner && ctxValue.memberManagement ? (
                      <PlexAccessPage />
                    ) : (
                      <p>Owner access management is unavailable.</p>
                    )
                  }
                />
                <Route
                  path="/admin"
                  element={
                    demo && user.owner ? (
                      <AdminPage />
                    ) : (
                      <p>Owner access required.</p>
                    )
                  }
                />
                <Route path="*" element={<Link to="/">Return home</Link>} />
              </Routes>
            )}
            {demo && catalog.isError && (
              <p role="alert">
                Library unavailable.{" "}
                <button onClick={() => catalog.refetch()}>Retry</button>
              </p>
            )}
            {removalEnabled && selected.size > 0 && (
              <BulkBar
                items={items}
                selected={selected}
                clear={() => setSelected(new Set())}
                review={(mode) => void review([...selected], mode)}
              />
            )}
          </main>
        </div>
        <MobileNav />
      </div>
      {preparing && <PreviewWait cancel={cancelPreview}/>}
      {removalEnabled && preview && (
        <ReviewDialog
          preview={preview}
          production={!demo}
          executionEnabled={executionEnabled}
          onClose={() => setPreview(null)}
          onConfirm={async (phrase, largeConfirmed) => {
            const result = await api<Job>(demo ? "/confirm" : "/removals/confirm", {
              previewId: preview.id,
              phrase,
              ...(demo ? { largeConfirmed } : { large: largeConfirmed }),
            });
            if (!demo && typeof result.dryRun !== "boolean") throw new Error("Removal request unavailable");
            setPreview(null);
            setSelected(new Set());
            refresh();
            notify(demo ? "Removal scheduled. Cancel in Activity within 60 seconds." : "Request submitted for review. View it in Activity.");
            navigate("/activity");
          }}
        />
      )}
      {toast && (
        <div role="status" className="toast">
          <span>{toast}</span>
          <button
            aria-label="Dismiss notification"
            onClick={() => setToast("")}
          >
            <X size={16} />
          </button>
        </div>
      )}
    </ctx.Provider>
  );
}
const queryClient = new QueryClient({
  defaultOptions: {
    queries: { retry: 1, staleTime: 10000, refetchOnWindowFocus: true },
  },
});
createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <App />
      </BrowserRouter>
    </QueryClientProvider>
  </React.StrictMode>,
);
