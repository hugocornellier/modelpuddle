import type { JobError } from "../plate/jobfile";

interface JobEditorProps {
  text: string;
  errors: readonly JobError[];
  onChange: (text: string) => void;
}

/** The job file as plain text, with the parser's errors listed under it. */
export function JobEditor({ text, errors, onChange }: JobEditorProps) {
  return (
    <section className="job-editor">
      <h2>Job file</h2>
      <textarea
        value={text}
        spellCheck={false}
        aria-label="Job file"
        onChange={(event) => onChange(event.target.value)}
      />
      {errors.length > 0 && (
        <ul className="job-errors">
          {errors.map((error) => (
            <li key={`${error.line}:${error.message}`}>
              Line {error.line}: {error.message}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
