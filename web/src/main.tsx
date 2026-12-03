import { StrictMode, Suspense, lazy } from "react";
import { createRoot } from "react-dom/client";
// Self-hosted Latin subsets: no third-party font request on the hot path.
import "@fontsource/instrument-sans/latin-400.css";
import "@fontsource/instrument-sans/latin-500.css";
import "@fontsource/instrument-sans/latin-600.css";
import "@fontsource/instrument-sans/latin-700.css";
import "@fontsource/ibm-plex-mono/latin-400.css";
import "@fontsource/ibm-plex-mono/latin-500.css";
import "./clerk-colours.css";
import "./styles.css";
import "./account.css";
import "./admin.css";
import "./cockpit.css";
import { applyTheme, readStoredTheme } from "./theme";
import { App } from "./App";
// Trace quiets the surface chrome, so it loads after App's stylesheets.
import "./trace.css";
// Run-time motion and marks any surface may use; surface sheets follow it.
import "./trace-motion.css";
import "./trace-profile.css";
import "./trace-procurement.css";
import "./trace-pages.css";
// Projects and Account: the table, one sheet and the title band.
import "./trace-home.css";
import "./profile-run.css";
// Table heading bands sit over every surface stylesheet.
import "./table-heads.css";
import "./cost-tables.css";
// Hover, selected, editing and to-check: one look for every table.
import "./states.css";
// Last, so its sizes hold over every surface stylesheet App imports.
import "./sizing.css";

applyTheme(readStoredTheme());

// A guest link opens the guest page in its own chunk, before App mounts, so
// no session or account call is made.
const GuestPage = lazy(() => import("./GuestPage"));
const guest = window.location.pathname === "/g";
// A person from outside the host organisation: the emailed item link (/p)
// and their own list (/party), in their own chunk, with no workbench.
const PartyPage = lazy(() => import("./PartyPage"));
const party = window.location.pathname === "/p" || /^\/party(\/|$)/.test(window.location.pathname);

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    {guest ? <Suspense fallback={null}><GuestPage /></Suspense> : party ? <Suspense fallback={null}><PartyPage /></Suspense> : <App />}
  </StrictMode>,
);
