#!/usr/bin/env bash
# The CLI puts its checked C toolchain (cc, make, nm, ar) first on PATH. The grading
# image supplies gcc and make. Every test runs in its own process: an assert ends
# only that test. No third-party tools.
set -euo pipefail
ROOT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
if [[ $# != 2 || ( "$1" != public && "$1" != grade ) ]]; then
  echo "Usage: $0 <public|grade> <workspace>" >&2
  exit 2
fi
trap 'echo "Environment error: C test setup failed." >&2; exit 2' ERR
export TZ=UTC LC_ALL=C LANG=C
# Ignore user compiler, linker and make configuration.
unset CFLAGS CPPFLAGS LDFLAGS LDLIBS CPATH C_INCLUDE_PATH LIBRARY_PATH GCC_EXEC_PREFIX COMPILER_PATH
unset MAKEFLAGS MFLAGS GNUMAKEFLAGS MAKEFILES MAKELEVEL CC AR
for tool in cc make nm ar; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "Environment error: $tool is required. Run puddle challenge setup first." >&2
    exit 2
  fi
done
suite="$ROOT_DIR/tests/public"
if [[ "$1" == grade ]]; then suite="$ROOT_DIR/secret/tests/grade"; fi
if [[ ! -d "$2/src" || ! -d "$suite" ]]; then
  echo "Environment error: workspace or test directory is missing." >&2
  exit 2
fi
temp=$(mktemp -d)
trap 'rm -rf "$temp"' EXIT
mkdir -p "$temp/repo" "$temp/build"
cp -R "$2/." "$temp/repo/"
# Submitted tests never take part; only the suite from the read-only input does.
rm -rf "$temp/repo/tests"
mkdir "$temp/repo/tests"
: > "$temp/names"
for file in "$suite"/test_*.c; do
  if [[ ! -f "$file" ]]; then continue; fi
  base=$(basename "$file")
  cp "$file" "$temp/repo/tests/$base"
  grep -E -o '^void[[:space:]]+test_[A-Za-z0-9_]+[[:space:]]*\([[:space:]]*void[[:space:]]*\)' "$file" |
    sed -E 's/^void[[:space:]]+//; s/[[:space:]]*\(.*$//' |
    while read -r name; do printf '%s %s\n' "$base" "$name"; done >> "$temp/names"
done
# The runner calls one named test and, only once it returns, writes a per-run token
# to descriptor 3. A process that ends any other way does not pass.
{
  printf '#define _POSIX_C_SOURCE 200809L\n#include <string.h>\n#include <unistd.h>\n'
  while read -r _ name; do printf 'void %s(void);\n' "$name"; done < "$temp/names"
  printf 'struct puddle_test { const char *name; void (*run)(void); };\n'
  printf 'static const struct puddle_test puddle_tests[] = {\n'
  while read -r _ name; do printf '  {"%s", %s},\n' "$name" "$name"; done < "$temp/names"
  printf '  {0, 0}\n};\n'
  printf 'int main(int argc, char **argv) {\n'
  printf '  if (argc != 3) return 3;\n'
  printf '  for (const struct puddle_test *t = puddle_tests; t->name; t++) {\n'
  printf '    if (strcmp(t->name, argv[1]) == 0) {\n'
  printf '      t->run();\n'
  printf '      return write(3, argv[2], strlen(argv[2])) == (ssize_t)strlen(argv[2]) ? 0 : 3;\n'
  printf '    }\n  }\n  return 3;\n}\n'
} > "$temp/repo/tests/puddle_main.c"
cat > "$temp/report.c" <<'C'
#define _POSIX_C_SOURCE 200809L
#include <errno.h>
#include <fcntl.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/types.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

#define LIMIT 2000
/* 10 ms ticks: 10 s per test and 45 s per suite, so both suites fit the grader's 120 s. */
#define TEST_TICKS 1000
static int budget = 4500;

static char *slurp(const char *path, size_t limit) {
  char *text = calloc(limit + 1, 1);
  FILE *f = path && *path ? fopen(path, "rb") : NULL;
  if (!text) exit(2);
  if (f) {
    size_t n = fread(text, 1, limit, f);
    text[n] = 0;
    fclose(f);
  }
  return text;
}

static void json_string(FILE *out, const char *s) {
  fputc('"', out);
  for (const unsigned char *p = (const unsigned char *)s; *p; p++) {
    if (*p == '"' || *p == '\\') fprintf(out, "\\%c", *p);
    else if (*p == '\n') fputs("\\n", out);
    else if (*p == '\t') fputs("\\t", out);
    else if (*p < 0x20 || *p == 0x7f) fprintf(out, "\\u%04x", *p);
    else if (*p >= 0x80) fputc('?', out);
    else fputc(*p, out);
  }
  fputc('"', out);
}

static void trim(char *s) {
  size_t n = strlen(s);
  while (n && (s[n - 1] == '\n' || s[n - 1] == ' ' || s[n - 1] == '\r')) s[--n] = 0;
}

int main(int argc, char **argv) {
  if (argc != 9) return 2;
  const char *mode = argv[1], *names_path = argv[2], *binary = argv[3], *build_log = argv[4];
  int built = strcmp(argv[5], "0") == 0;
  const char *policy_path = argv[6], *scratch = argv[7], *output = argv[8];
  char *policy = slurp(policy_path, LIMIT);
  trim(policy);
  char token[40];
  unsigned char raw[16];
  FILE *urandom = fopen("/dev/urandom", "rb");
  if (!urandom || fread(raw, 1, sizeof raw, urandom) != sizeof raw) return 2;
  fclose(urandom);
  for (int i = 0; i < 16; i++) snprintf(token + 2 * i, 3, "%02x", raw[i]);
  /* Read every name first: no descriptor of ours stays open while tests run. */
  char *list = slurp(names_path, 1 << 20);
  char *cursor = list;
  /* Rows are written after counting, so keep them in a growable buffer. */
  size_t cap = 1 << 16, len = 0;
  char *rows = malloc(cap);
  if (!rows) return 2;
  int total = 0, passed = 0;
  char file[512], name[512];
  int used = 0;
  while (sscanf(cursor, "%511s %511s%n", file, name, &used) == 2) {
    cursor += used;
    char status_text[128] = "";
    char *message = NULL;
    int ok = 0;
    if (!built) {
      char *log = slurp(build_log, LIMIT);
      trim(log);
      message = malloc(strlen(log) + 64);
      sprintf(message, "Build failed: %s", log);
      free(log);
    } else if (*policy) {
      message = strdup(policy);
    } else if (budget <= 0) {
      message = strdup("not run: the suite used up its 45 s time budget");
    } else {
      int pipefd[2];
      if (pipe(pipefd) != 0) return 2;
      pid_t pid = fork();
      if (pid < 0) return 2;
      if (pid == 0) {
        setpgid(0, 0);
        int devnull = open("/dev/null", O_RDONLY);
        int log = open(scratch, O_WRONLY | O_CREAT | O_TRUNC, 0600);
        if (devnull < 0 || log < 0) _exit(126);
        close(pipefd[0]);
        dup2(devnull, 0);
        dup2(log, 1);
        dup2(log, 2);
        if (pipefd[1] != 3) { dup2(pipefd[1], 3); close(pipefd[1]); }
        execl(binary, binary, name, token, (char *)0);
        _exit(127);
      }
      close(pipefd[1]);
      fcntl(pipefd[0], F_SETFL, O_NONBLOCK);
      int status = 0, waited = 0;
      struct timespec tick = {0, 10 * 1000 * 1000};
      for (;;) {
        pid_t r = waitpid(pid, &status, WNOHANG);
        if (r == pid) break;
        if (r < 0 && errno != EINTR) break;
        if (++waited > TEST_TICKS || --budget < 0) {
          kill(-pid, SIGKILL);
          kill(pid, SIGKILL);
          waitpid(pid, &status, 0);
          snprintf(status_text, sizeof status_text, waited > TEST_TICKS ? "timed out after 10 s" : "timed out: the suite used up its 45 s time budget");
          break;
        }
        nanosleep(&tick, NULL);
      }
      kill(-pid, SIGKILL);
      char seen[64] = "";
      ssize_t n = read(pipefd[0], seen, sizeof seen - 1);
      if (n > 0) seen[n] = 0;
      close(pipefd[0]);
      if (!*status_text) {
        if (WIFEXITED(status) && WEXITSTATUS(status) == 0 && strcmp(seen, token) == 0) ok = 1;
        else if (WIFEXITED(status) && WEXITSTATUS(status) == 0) snprintf(status_text, sizeof status_text, "test ended without returning");
        else if (WIFEXITED(status)) snprintf(status_text, sizeof status_text, "exit status %d", WEXITSTATUS(status));
        else if (WIFSIGNALED(status)) snprintf(status_text, sizeof status_text, "killed by signal %d", WTERMSIG(status));
        else snprintf(status_text, sizeof status_text, "did not finish");
      }
      if (!ok) {
        char *log = slurp(scratch, LIMIT);
        trim(log);
        message = malloc(strlen(log) + sizeof status_text + 8);
        if (*log) sprintf(message, "%s: %s", status_text, log);
        else sprintf(message, "%s", status_text);
        free(log);
      }
    }
    total++;
    if (ok) passed++;
    /* Bound each row: name, status and a message of at most LIMIT bytes (escaped x6). */
    size_t need = len + strlen(file) + strlen(name) + 6 * (message ? strlen(message) : 0) + 128;
    if (need > cap) {
      while (need > cap) cap *= 2;
      rows = realloc(rows, cap);
      if (!rows) return 2;
    }
    FILE *row = fmemopen(rows + len, cap - len, "w");
    if (!row) return 2;
    if (total > 1) fputc(',', row);
    char full[1100];
    snprintf(full, sizeof full, "%s::%s", file, name);
    fputs("{\"fullName\":", row);
    json_string(row, full);
    fprintf(row, ",\"status\":\"%s\",\"failureMessages\":[", ok ? "passed" : "failed");
    if (!ok) json_string(row, message && *message ? message : "Test did not pass");
    fputs("]}", row);
    long written = ftell(row);
    fclose(row);
    len += (size_t)written;
    free(message);
  }
  free(list);
  if (total == 0) {
    char *log = slurp(build_log, LIMIT);
    trim(log);
    char *message = malloc(strlen(log) + 64);
    sprintf(message, "No tests discovered%s%s", *log ? ": " : "", log);
    len = 0;
    FILE *row = fmemopen(rows, cap, "w");
    fputs("{\"fullName\":\"c tests\",\"status\":\"failed\",\"failureMessages\":[", row);
    json_string(row, message);
    fputs("]}", row);
    len = (size_t)ftell(row);
    fclose(row);
    total = 1;
    free(message);
  }
  FILE *out = strcmp(output, "-") == 0 ? stdout : fopen(output, "w");
  if (!out) { fprintf(stderr, "Environment error: cannot write report\n"); return 2; }
  fprintf(out, "{\"numTotalTests\":%d,\"numPassedTests\":%d,\"numFailedTests\":%d,\"numPendingTests\":0,\"success\":%s,\"testResults\":[{\"name\":", total, passed, total - passed, passed == total ? "true" : "false");
  json_string(out, mode);
  fputs(",\"assertionResults\":[", out);
  fwrite(rows, 1, len, out);
  fputs("]}]}\n", out);
  if (out != stdout && fclose(out) != 0) { fprintf(stderr, "Environment error: cannot write report\n"); return 2; }
  return passed == total ? 0 : 1;
}
C
if ! cc -std=c11 -O1 -o "$temp/report" "$temp/report.c" >"$temp/report-build.log" 2>&1; then
  cat "$temp/report-build.log" >&2
  echo "Environment error: cannot build the C test reporter." >&2
  exit 2
fi
tests=$(cd "$temp/repo" && ls tests/*.c | tr '\n' ' ')
status=0
make -s -C "$temp/repo" BUILD="$temp/build" TESTS="$tests" puddle-tests >"$temp/build.log" 2>&1 || status=$?
# Code under src/ may not replace the process's own exit, signal or assert
# machinery: a test then could not fail. Reserved names (leading _) are refused too.
: > "$temp/policy"
if [[ $status == 0 ]]; then
  strip=0
  if [[ $(uname -s) == Darwin ]]; then strip=1; fi
  nm -g "$temp/build/libsrc.a" 2>/dev/null | awk -v strip="$strip" '
    NF >= 2 && $(NF-1) ~ /^[A-Za-z]$/ {
      type = $(NF-1); name = $NF
      if (strip == 1) sub(/^_/, "", name)
      if (type == "U" || type == "w" || type == "v") {
        if (name ~ /^(exit|_exit|_Exit|quick_exit|at_quick_exit|atexit|__cxa_atexit|abort|signal|sigaction|sigset|bsd_signal|sysv_signal|__sysv_signal|raise|kill|alarm|setjmp|longjmp|_setjmp|_longjmp|sigsetjmp|siglongjmp|__sigsetjmp|__longjmp_chk|fork|vfork|system|popen|posix_spawn|posix_spawnp|execl|execle|execlp|execv|execve|execvp|execvpe|fexecve|syscall|ptrace|dlopen|dlsym|pthread_exit|pthread_kill|thrd_exit)$/)
          print "src/ may not call " name
      } else if (type ~ /^[A-TV-Z]$/) {
        if (name == "main" || name ~ /^_/ || name ~ /^(exit|abort|atexit|signal|sigaction|raise|kill|write|fork|waitpid)$/)
          print "src/ may not define " name
      }
    }' | sort -u | head -5 | tr '\n' ' ' > "$temp/policy"
fi
sed -n '1,200p' "$temp/build.log" | cut -b 1-500 >&2
trap - ERR
cd "$temp/repo"
"$temp/report" "$1" "$temp/names" "$temp/build/puddle-tests" "$temp/build.log" "$status" "$temp/policy" "$temp/test-output" "${VITEST_JSON_OUTPUT:--}"
