import { useEffect, useRef, useState, type FormEvent } from 'react';
import { createReport, loadReceipt, loadSession, loadSubmission, validSubmissionKey, ReportError, type Receipt } from './reportClient';
import './reports.css';

type Phase = 'loading' | 'ready' | 'sending' | 'checking' | 'saved' | 'blocked';
export default function App() {
  const [phase, setPhase] = useState<Phase>('loading');
  const [title, setTitle] = useState('');
  const [error, setError] = useState('');
  const [saved, setSaved] = useState<Receipt | null>(null);
  const [recoveryKey, setRecoveryKey] = useState('');
  const [canCheck, setCanCheck] = useState(false);
  const csrf = useRef('');
  const flight = useRef(false);
  const mounted = useRef(false);
  const posting = useRef<AbortController | null>(null);
  function showSaved(result: Receipt) {
    const url = new URL(location.href); url.searchParams.set('report', result.id); url.searchParams.delete('submission');
    history.replaceState(null, '', url.pathname + url.search + url.hash);
    setSaved(result); setError(''); setRecoveryKey(''); setCanCheck(false); setPhase('saved');
  }
  useEffect(() => {
    mounted.current = true;
    const controller = new AbortController();
    async function start() {
      const query = new URL(location.href).searchParams;
      const key = query.get('submission');
      if (validSubmissionKey(key)) setRecoveryKey(key);
      try {
        csrf.current = await loadSession(controller.signal);
        const id = query.get('report');
        const result = key !== null ? await loadSubmission(key, controller.signal) : id !== null ? await loadReceipt(id, controller.signal) : null;
        if (!controller.signal.aborted) { if (result) showSaved(result); else setPhase('ready'); }
      } catch (failure) {
        if (!controller.signal.aborted) {
          const kind = failure instanceof ReportError ? failure.kind : 'load';
          setError(failure instanceof ReportError ? failure.message : 'The report service could not be loaded.');
          setCanCheck(validSubmissionKey(key) && (kind === 'missing' || kind === 'load'));
          setPhase('blocked');
        }
      }
    }
    void start();
    return () => { mounted.current = false; controller.abort(); posting.current?.abort(); };
  }, []);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (flight.current || phase !== 'ready') return;
    flight.current = true;
    setError(''); setCanCheck(false); setPhase('sending');
    const controller = new AbortController(); posting.current = controller;
    try {
      // A key identifies this intent; the browser's network replay retains it.
      const key = crypto.randomUUID(); setRecoveryKey(key);
      const url = new URL(location.href); url.searchParams.delete('report'); url.searchParams.set('submission', key);
      history.replaceState(null, '', url.pathname + url.search + url.hash);
      const result = await createReport(title, csrf.current, key, controller.signal);
      if (mounted.current) showSaved(result);
    } catch (failure) {
      if (!mounted.current) return;
      const kind = failure instanceof ReportError ? failure.kind : 'unknown';
      setError(failure instanceof ReportError ? failure.message : new ReportError('unknown').message);
      if (kind === 'validation') {
        const url = new URL(location.href); url.searchParams.delete('submission');
        history.replaceState(null, '', url.pathname + url.search + url.hash); setRecoveryKey('');
      }
      setCanCheck(kind === 'unknown' || kind === 'conflict');
      setPhase(kind === 'validation' ? 'ready' : 'blocked');
    } finally { flight.current = false; posting.current = null; }
  }
  async function checkResult() {
    if (flight.current || phase !== 'blocked' || !canCheck || !validSubmissionKey(recoveryKey)) return;
    flight.current = true; setPhase('checking'); setError('');
    const controller = new AbortController(); posting.current = controller;
    try {
      const result = await loadSubmission(recoveryKey, controller.signal);
      if (mounted.current) showSaved(result);
    } catch (failure) {
      if (!mounted.current) return;
      setError(failure instanceof ReportError && failure.kind === 'missing' ?
        'A completed save was not found yet. Check again before creating another report.' :
        failure instanceof ReportError ? failure.message : 'The report service could not be loaded.');
      setPhase('blocked');
    } finally { flight.current = false; posting.current = null; }
  }
  function another() {
    const url = new URL(location.href); url.searchParams.delete('report'); url.searchParams.delete('submission');
    history.replaceState(null, '', url.pathname + url.search + url.hash);
    setSaved(null); setTitle(''); setError(''); setRecoveryKey(''); setCanCheck(false); setPhase('ready');
  }
  return <main className="report-shell" data-phase={phase}>
    <header><p className="eyebrow">Kranbelk · Reports</p><h1>{saved ? 'Report saved' : 'Create a report'}</h1></header>
    {phase === 'loading' && <p role="status">Checking your session…</p>}
    {phase === 'checking' && <p role="status">Checking the saved result…</p>}
    {error && <p role="alert" className="error">{error}</p>}
    {saved ? <section aria-label="Saved report">
      <p className="reference">Report <strong data-report-id={saved.id}>{saved.id}</strong></p>
      <h2 className="saved-title">{saved.title}</h2>
      <p role="status">{saved.delivery === 'queued' ? 'Notification queued.' : saved.delivery === 'pending' ?
        'Notification delivery is pending.' : 'Delivery status is not tracked on this page.'}</p>
      <p>Do not submit the same report again to retry notification delivery.</p>
      <button type="button" onClick={another}>Create another report</button>
    </section> : <form onSubmit={submit}>
      <label htmlFor="title">Report title</label>
      <input id="title" value={title} onChange={event => setTitle(event.target.value)} required
        disabled={phase !== 'ready'} aria-describedby="title-help" />
      <p id="title-help">Your title will be checked before saving.</p>
      <button type="submit" disabled={phase !== 'ready'}>{phase === 'sending' ? 'Saving…' : 'Save report'}</button>
    </form>}
    {canCheck && recoveryKey && <p><button id="check-result" type="button" disabled={phase !== 'blocked'} onClick={checkResult}>Check save result</button></p>}
    <footer>Saved reports are visible only to their owner.</footer>
  </main>;
}
