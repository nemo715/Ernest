"use client";

// Console shell: sticky sidebar with the bulbul wordmark, sectioned
// navigation and a live server status, plus the content column.
// Every console page renders inside <Shell>.
//
// On small screens the sidebar becomes a slide-in drawer behind a
// scrim, toggled by the hamburger in the top bar.

import Link from "next/link";
import { usePathname } from "next/navigation";
import { useEffect, useState, ReactNode } from "react";
import { healthz } from "@/lib/api";
import { BulbulLogo } from "@/components/BulbulLogo";

const NAV = [
  { section: "Operate", links: [
    { href: "/", label: "Overview" },
    { href: "/approvals", label: "Approvals" },
  ]},
  { section: "Observe", links: [
    { href: "/runs", label: "Runs & traces" },
    { href: "/sessions", label: "Sessions" },
    { href: "/failures", label: "Failures" },
    { href: "/audit", label: "Audit log" },
  ]},
  { section: "Configure", links: [
    { href: "/agents", label: "Agents" },
  ]},
  { section: "Learn", links: [
    { href: "/docs", label: "Docs" },
  ]},
];

export function Shell({ children }: { children: ReactNode }) {
  const pathname = usePathname();
  const [online, setOnline] = useState<boolean | null>(null);
  const [menuOpen, setMenuOpen] = useState(false);

  useEffect(() => {
    let alive = true;
    const tick = async () => {
      const ok = await healthz();
      if (alive) setOnline(ok);
    };
    tick();
    const t = setInterval(tick, 5000);
    return () => {
      alive = false;
      clearInterval(t);
    };
  }, []);

  // Close the drawer on navigation.
  useEffect(() => {
    setMenuOpen(false);
  }, [pathname]);

  const isActive = (href: string) =>
    href === "/" ? pathname === "/" : pathname.startsWith(href);

  return (
    <div className={`shell ${menuOpen ? "menu-open" : ""}`}>
      <button
        type="button"
        className="menu-toggle"
        aria-expanded={menuOpen}
        aria-controls="sidebar"
        aria-label={menuOpen ? "Close navigation" : "Open navigation"}
        onClick={() => setMenuOpen((o) => !o)}
      >
        <span />
        <span />
        <span />
      </button>
      {menuOpen && <div className="scrim" onClick={() => setMenuOpen(false)} />}

      <aside className="sidebar" id="sidebar">
        <Link href="/" className="brand" style={{ textDecoration: "none" }}>
          <BulbulLogo size={42} />
          <span className="brand-name">
            ernest<em>·console</em>
          </span>
        </Link>
        <nav className="nav">
          {NAV.map((group) => (
            <div key={group.section}>
              <div className="nav-section">{group.section}</div>
              {group.links.map((l) => (
                <Link
                  key={l.href}
                  href={l.href}
                  className={`nav-link ${isActive(l.href) ? "active" : ""}`}
                >
                  {l.label}
                  {l.href === "/approvals" && <PendingDot />}
                </Link>
              ))}
            </div>
          ))}
        </nav>
        <div className="sidebar-footer">
          <div className="server-status">
            <span
              className={`pulse ${online === null ? "" : online ? "online" : "offline"}`}
            />
            {online === null ? "connecting…" : online ? "server online" : "server offline"}
          </div>
          <div className="mono" style={{ fontSize: 10.5 }}>
            ernest console · http://127.0.0.1:9090
          </div>
        </div>
      </aside>
      <main className="content">{children}</main>
    </div>
  );
}

function PendingDot() {
  return <span className="dot" />;
}
