import { useEffect, useMemo, useState } from "react";

import { planJob } from "./planner";
import { formatMoney } from "./plate/units";
import { SAMPLE_JOB } from "./sample";
import { ExportBar } from "./ui/ExportBar";
import { JobEditor } from "./ui/JobEditor";
import { PlateList } from "./ui/PlateList";
import { Preview } from "./ui/Preview";
import { QuotePanel } from "./ui/QuotePanel";
import { loadJobText, saveJobText } from "./ui/storage";

export default function App() {
  const [text, setText] = useState(() => loadJobText() ?? SAMPLE_JOB);
  const [selected, setSelected] = useState(0);
  const job = useMemo(() => planJob(text), [text]);

  useEffect(() => {
    saveJobText(text);
  }, [text]);

  const index = Math.min(selected, Math.max(job.plates.length - 1, 0));
  const plate = job.plates[index];

  return (
    <div className="app">
      <header className="app-header">
        <h1>Cut planner</h1>
        <span className="job-total">
          Job total: {job.total === null ? "incomplete" : formatMoney(job.total)}
        </span>
        <button type="button" onClick={() => setText(SAMPLE_JOB)}>
          Load sample
        </button>
      </header>
      <main className="workspace">
        <JobEditor text={text} errors={job.errors} onChange={setText} />
        <aside className="plates">
          <h2>Plates</h2>
          <PlateList plates={job.plates} selected={index} onSelect={setSelected} />
        </aside>
        {plate && (
          <div className="detail">
            <Preview plate={plate} />
            <ExportBar plate={plate} />
            <QuotePanel plate={plate} />
          </div>
        )}
      </main>
    </div>
  );
}
