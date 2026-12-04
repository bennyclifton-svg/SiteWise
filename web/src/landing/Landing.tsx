// The public front door: one headline beside the project being told what to
// do (Told.tsx), then the sample project being built in front of the visitor
// (Stage.tsx): the profile filling in as a real Update
// does, then the cost plan, the program and the tenders. Shown to a
// signed-out visitor at "/", and to anyone at "/welcome". It reads nothing
// from the server. The screens are a sample project: the Seven Hills
// Townhouses (docs/landing_demo_corpus). Every time it states was measured
// on that project (speed.ts).

import { useEffect } from "react";
import { GroundButton } from "../GroundButton";
import { Wordmark } from "../Wordmark";
import { Stage } from "./Stage";
import { Told } from "./Told";
import { SPEED, took } from "./speed";
import "./landing.css";

export default function Landing({ onStart, onSignIn }: { onStart: () => void; onSignIn: () => void }) {
  useEffect(() => {
    const title = document.title;
    document.title = "SiteWise: tenders, RFIs and claims, done by asking";
    return () => { document.title = title; };
  }, []);

  return (
    <div className="landing">
      <a className="sr-only skip-link" href="#main">Skip to content</a>
      <header className="landing-top landing-wrap">
        <Wordmark height={36} />
        <span className="sr-only">SiteWise</span>
        <nav aria-label="Main">
          <a className="landing-wide" href="#stage">What it builds</a>
          <a className="landing-wide" href="/how-it-works.html">How it works</a>
          <button type="button" className="landing-link" onClick={onSignIn}>Sign in</button>
          <GroundButton primary small onClick={onStart}>Start free</GroundButton>
        </nav>
      </header>

      <main id="main" className="landing-wrap">
        <div className="landing-sheet">
          <section className="landing-open perspex" aria-labelledby="landing-title">
            <h1 id="landing-title">Tenders, RFIs and claims, done by asking.</h1>
            <Told />
            <div className="landing-open-side">
              <p className="landing-lede">Type it or say it. SiteWise does the work and shows you what it did. Nothing is sent until you approve it.</p>
              <p className="landing-lede landing-lede-2">Drop in the folder you already have. It files every drawing, report and quote, and builds the job from them.</p>
              {/* The sample project's own measured times, and the Starter plan's price per document. */}
              <dl className="landing-speed">
                <div><dt>{took(SPEED.folderMs)}</dt><dd>to file a folder of {SPEED.folderDocs} documents</dd></div>
                <div><dt>{took(SPEED.updateMs)}</dt><dd>to read them into the project profile</dd></div>
                <div><dt>10¢</dt><dd>a document on Starter: 500 a month for $50</dd></div>
              </dl>
              <p className="landing-speed-note">Times measured on the sample project shown here.</p>
              <div className="landing-act">
                <GroundButton primary className="landing-cta" onClick={onStart}>Start a project free</GroundButton>
                <span>Your first project is free.</span>
              </div>
            </div>
          </section>

          <Stage />

          <section className="landing-price" id="pricing" aria-labelledby="landing-price-title">
            <h2 id="landing-price-title">Your first project is free.</h2>
            <div className="landing-price-table">
              <table>
                <thead>
                  {/* One column per plan (owner, 3 December 2026). */}
                  <tr><th scope="col">Plan</th><th scope="col">Free</th><th scope="col">Starter</th><th scope="col">Team</th></tr>
                </thead>
                <tbody>
                  <tr><th scope="row">Price, ex GST</th><td className="amt">$0</td><td className="amt">$50 a month</td><td className="amt">$200 a month</td></tr>
                  <tr><th scope="row">Projects</th><td>1</td><td>5</td><td>Unlimited</td></tr>
                  <tr><th scope="row">Documents a month</th><td>50</td><td>500</td><td>3,000</td></tr>
                  <tr><th scope="row">Users</th><td>1</td><td>1</td><td>Up to 5</td></tr>
                </tbody>
              </table>
            </div>
            <p className="landing-fine">Australian dollars. Pay yearly and get two months free. <a href="/legal/pricing.html">Full pricing</a></p>
            <GroundButton primary className="landing-cta landing-price-cta" onClick={onStart}>Start a project free</GroundButton>
          </section>

        </div>
      </main>

      <footer className="landing-foot landing-wrap">
        <span>SiteWise. For Australian project managers, designers and builders. Screens show a sample project.</span>
        <nav aria-label="Legal">
          <a href="/legal/pricing.html">Pricing</a>
          <a href="/legal/terms.html">Terms</a>
          <a href="/legal/privacy.html">Privacy</a>
        </nav>
      </footer>
    </div>
  );
}
