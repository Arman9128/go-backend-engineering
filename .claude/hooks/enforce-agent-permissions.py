#!/usr/bin/env python3
"""PreToolUse permission hook for the project's agent workflow.

Every tool call of the main session (the orchestrator) and of each subagent
passes through here. Anything not explicitly allowed below is denied. The
roles and the workflow this enforces are described in CLAUDE.md.

The hook answers with nothing (allowed), "deny", or "ask" (the user must
confirm in Claude Code's own prompt). It never relies on an agent's word.
"""

import json
import re
import shlex
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
WORKFLOW = ROOT / ".claude" / "workflow"
ACTIVE_TASK = WORKFLOW / "active-task.json"
COMMIT_MESSAGE = WORKFLOW / "commit-msg.txt"
INTEGRATION_SCRIPT = ROOT / "scripts" / "integration-test.sh"
HOOK_TESTS = ".claude/hooks/tests"

ORCHESTRATOR = "orchestrator"
PLANNER = "spec-planner"
DEVELOPER = "full-stack-developer"
CODE_REVIEWER = "code-reviewer"
VALIDATOR = "test-validator"
SECURITY = "security-auditor"
ARCHITECTURE = "architecture-reviewer"
DOCS = "documentation-guardian"

SUBAGENT_TYPES = {
    PLANNER, DEVELOPER, CODE_REVIEWER, VALIDATOR, SECURITY, ARCHITECTURE, DOCS,
}
KNOWN_ROLES = SUBAGENT_TYPES | {ORCHESTRATOR}

EDIT_TOOLS = {"Edit", "Write", "MultiEdit", "NotebookEdit"}
READ_TOOLS = {"Read", "Glob", "Grep"}
# Coordination tools only the main session needs.
ORCHESTRATOR_TOOLS = {"ToolSearch", "SendMessage", "ListAgents", "AskUserQuestion"}

APPROVED = "IMPLEMENTATION_APPROVED"
CLOSED = {"COMPLETED", "CANCELLED"}
TASK_LEVELS = {"S", "M", "L"}

# Substitution and line breaks run commands even inside double quotes.
ALWAYS_FORBIDDEN = ("`", "$(", "\n", "\r")
# Outside quotes these chain, pipe, redirect, background or group commands.
SHELL_OPERATORS = set("();<>|&")

GO_TEST_FLAGS = {"-race", "-count=1", "-v", "-short", "-cover"}
GO_PACKAGE = re.compile(r"^\./(\.\.\.|(cmd|internal)(/[A-Za-z0-9_-]+)*(/\.\.\.)?/?)$")
GO_RUN_FILTER = re.compile(r"^[A-Za-z0-9_^$.*()/|-]+$")
INTEGRATION_ENV = {"POSTGRES_INTEGRATION", "REDIS_INTEGRATION"}

GIT_READ_SUBCOMMANDS = {"status", "diff", "log", "show", "ls-files"}
# Git options that write files, run programs or read outside the repository.
GIT_FORBIDDEN_OPTIONS = (
    "--output", "--no-index", "--ext-diff", "--textconv", "--exec",
    "--upload-pack", "--receive-pack", "--paginate",
)
ORCHESTRATOR_READ_COMMANDS = {"ls", "cat", "head", "tail", "wc", "grep"}

SECRET_TEXT = re.compile(
    r"(^|[/\\\s=:'\"])\.env(?!\.example(?![\w.-]))|(^|/)\.git(/|$)|\.ssh|\.aws|credentials|id_rsa|id_ed25519"
    r"|\.(pem|key|p12|pfx)$",
    re.IGNORECASE,
)


# --- decisions --------------------------------------------------------------

def decide(decision, reason):
    print(json.dumps({
        "hookSpecificOutput": {
            "hookEventName": "PreToolUse",
            "permissionDecision": decision,
            "permissionDecisionReason": reason,
        }
    }))
    sys.exit(0)


def deny(reason):
    decide("deny", reason)


def ask(reason):
    decide("ask", reason)


def allow():
    sys.exit(0)


# --- paths ------------------------------------------------------------------

def inside(path, directory):
    try:
        path.relative_to(directory)
        return True
    except ValueError:
        return False


def project_path(raw):
    if not isinstance(raw, str) or not raw:
        return None
    candidate = Path(raw)
    if not candidate.is_absolute():
        candidate = ROOT / candidate
    return candidate.resolve(strict=False)


def is_secret(path):
    for part in path.parts:
        if part in {".git", ".ssh", ".aws", "credentials", "id_rsa", "id_ed25519"}:
            return True
        if part == ".env" or (part.startswith(".env.") and part != ".env.example"):
            return True
    return path.suffix.lower() in {".pem", ".key", ".p12", ".pfx"}


def protected_from_agents(path):
    """Files no subagent may write: workflow control, permissions, secrets."""
    if path in {ROOT / "CLAUDE.md", ROOT / ".gitignore"}:
        return True
    if any(inside(path, ROOT / d) for d in (".git", ".claude", "docs/agent-workflow")):
        return True
    return is_secret(path)


def relative_entry(raw):
    """Resolves a task path entry: relative, inside the project, not the root."""
    if not isinstance(raw, str) or not raw.strip():
        return None
    relative = Path(raw)
    if relative.is_absolute() or ".." in relative.parts:
        return None
    candidate = (ROOT / relative).resolve(strict=False)
    if candidate == ROOT or not inside(candidate, ROOT):
        return None
    return candidate


def documentation_path(path):
    if path == ROOT / "README.md":
        return True
    return inside(path, ROOT / "docs") and not inside(path, ROOT / "docs/agent-workflow")


# --- active task --------------------------------------------------------------

def check_task(task):
    """Returns why a task record is invalid, or None when it is valid."""
    if not isinstance(task, dict):
        return "the task must be a JSON object"
    if not isinstance(task.get("task_id"), str) or not task["task_id"].strip():
        return "task_id is required"
    if task.get("approved_by") != "user":
        return "approved_by must be 'user'"
    status = task.get("status")
    if status in CLOSED:
        return None
    if status != APPROVED:
        return f"status must be {APPROVED} or one of {sorted(CLOSED)}"
    if "level" in task and task["level"] not in TASK_LEVELS:
        return "level must be S, M or L"

    allowed = task.get("allowed_paths")
    if not isinstance(allowed, list) or not allowed:
        return "allowed_paths must list at least one file"
    for raw in allowed:
        path = relative_entry(raw)
        if path is None:
            return f"invalid allowed path {raw!r}"
        if protected_from_agents(path):
            return f"allowed path {raw!r} is a protected file"

    docs = task.get("docs_paths", [])
    if not isinstance(docs, list):
        return "docs_paths must be a list"
    for raw in docs:
        path = relative_entry(raw)
        if path is None or not documentation_path(path) or is_secret(path):
            return f"docs path {raw!r} is not README.md or a file under docs/"
    return None


def active_task():
    try:
        task = json.loads(ACTIVE_TASK.read_text())
    except (OSError, json.JSONDecodeError):
        return None
    if check_task(task) is not None or task.get("status") != APPROVED:
        return None
    return task


def task_files(key):
    task = active_task()
    if task is None:
        return set()
    return {p for p in (relative_entry(raw) for raw in task.get(key, [])) if p is not None}


# --- file edits -----------------------------------------------------------------

def check_edit(role, tool, tool_input):
    path = project_path(tool_input.get("file_path") or tool_input.get("notebook_path"))
    if path is None or not inside(path, ROOT):
        deny("Editing files outside the project is not allowed.")

    if role == DEVELOPER:
        if protected_from_agents(path):
            deny("The developer cannot modify workflow, permission, Git or secret files.")
        if path not in task_files("allowed_paths"):
            deny("The developer may modify only the files of the user-approved active task.")
        allow()

    if role == DOCS:
        if path not in task_files("docs_paths"):
            deny("Documentation Guardian may edit only the docs_paths of the approved active task.")
        allow()

    if role == ORCHESTRATOR:
        if path == ACTIVE_TASK:
            if tool != "Write":
                deny("active-task.json may only be replaced with Write.")
            try:
                task = json.loads(tool_input.get("content") or "")
            except (json.JSONDecodeError, TypeError):
                deny("Proposed active-task.json is not valid JSON.")
            problem = check_task(task)
            if problem:
                deny(f"Proposed active-task.json is invalid: {problem}.")
            if task.get("status") in CLOSED:
                allow()  # Closing a task only revokes permissions.
            ask(
                "The orchestrator asks to grant the developer write access. Check the "
                "task ID, level and every allowed and docs path before approving."
            )
        if inside(path, WORKFLOW) or inside(path, ROOT / "docs/agent-workflow"):
            allow()
        deny("The orchestrator may edit workflow files only.")

    deny(f"Agent role '{role}' cannot edit files.")


# --- shell commands ----------------------------------------------------------------

def parse(command):
    if not isinstance(command, str) or not command.strip():
        return None
    if any(token in command for token in ALWAYS_FORBIDDEN):
        return None
    # Split like the shell: operators outside quotes become tokens of their
    # own; inside quotes, as in -run 'A|B', they stay part of a word.
    lexer = shlex.shlex(command, posix=True, punctuation_chars=True)
    lexer.whitespace_split = True
    try:
        parts = list(lexer)
    except ValueError:
        return None
    if any(part and set(part) <= SHELL_OPERATORS for part in parts):
        return None
    return parts or None


def go_test_args_ok(args):
    packages = 0
    i = 0
    while i < len(args):
        arg = args[i]
        if arg in GO_TEST_FLAGS:
            i += 1
        elif arg == "-run" and i + 1 < len(args) and GO_RUN_FILTER.match(args[i + 1]):
            i += 2
        elif arg.startswith("-run=") and GO_RUN_FILTER.match(arg[5:]):
            i += 1
        elif GO_PACKAGE.match(arg):
            packages += 1
            i += 1
        else:
            return False
    return packages > 0


def go_ok(args, env):
    if args and args[0] == "test":
        return go_test_args_ok(args[1:])
    if env:
        return False
    if args == ["build", "./..."]:
        return True
    if args and args[0] == "vet":
        return len(args) > 1 and all(GO_PACKAGE.match(a) for a in args[1:])
    return False


def gofmt_ok(role, args):
    if len(args) < 2 or args[0] not in {"-l", "-w"}:
        return False
    paths = [project_path(a) for a in args[1:]]
    if any(p is None or not inside(p, ROOT) or is_secret(p) for p in paths):
        return False
    if args[0] == "-l":
        return True
    # Rewriting files: the developer, and only the active task's Go files.
    allowed = task_files("allowed_paths")
    return role == DEVELOPER and all(p in allowed and p.suffix == ".go" for p in paths)


def web_ok(name, args):
    if name == "npm":
        return args in (["--prefix", "web", "run", "lint"], ["--prefix", "web", "run", "build"], ["--prefix", "web", "run", "test"])
    if name == "npx":
        # -p web: npx runs tsc from the repository root, which has no tsconfig.
        return args == ["--prefix", "web", "tsc", "--noEmit", "-p", "web"]
    return False


def git_read_ok(args):
    if not args or args[0] not in GIT_READ_SUBCOMMANDS:
        return False
    for arg in args[1:]:
        if arg.startswith(GIT_FORBIDDEN_OPTIONS) or SECRET_TEXT.search(arg):
            return False
    return True


def check_git_write(args):
    """Staging, commits and pushes: orchestrator only, each confirmed by the user."""
    sub = args[0] if args else ""
    if sub == "add":
        paths = args[1:]
        if not paths or any(a.startswith("-") or a in {".", "*"} for a in paths):
            deny("git add needs explicit file paths and no options.")
        for raw in paths:
            path = project_path(raw)
            if path is None or not inside(path, ROOT) or path == ROOT or is_secret(path):
                deny(f"git add of {raw!r} is not allowed.")
        ask(f"Stage these files: {' '.join(paths)}")

    if sub == "commit":
        if len(args) != 3 or args[1] != "-F" or project_path(args[2]) != COMMIT_MESSAGE:
            deny("Commit only with: git commit -F .claude/workflow/commit-msg.txt")
        try:
            message = COMMIT_MESSAGE.read_text()
        except OSError:
            deny("The commit message file does not exist.")
        if not message.strip():
            deny("The commit message is empty.")
        if re.search(r"co-authored-by", message, re.IGNORECASE):
            deny("Commit messages must not carry a Co-Authored-By trailer.")
        ask(f"Commit with this message:\n\n{message.strip()}")

    if sub == "push":
        if args != ["push", "origin", "main"]:
            deny("Push only with: git push origin main")
        ask("Push main to origin.")

    deny(f"git {sub} is not allowed.")


def orchestrator_read_ok(name, args):
    if name not in ORCHESTRATOR_READ_COMMANDS:
        return False
    for arg in args:
        if SECRET_TEXT.search(arg):
            return False
        if name == "grep" and arg.startswith("--"):
            if arg[2:].startswith(("recursive", "dereference-recursive", "directories")):
                return False  # Recursive search could print secret files.
        elif name == "grep" and arg.startswith("-") and set(arg[1:]) & {"r", "R", "d"}:
            return False
        if not arg.startswith("-"):
            path = Path(arg)
            if ".." in path.parts:
                return False
            if path.is_absolute() and not inside(path.resolve(strict=False), ROOT):
                return False
    return True


def check_bash(role, command):
    parts = parse(command)
    if parts is None:
        deny("Command chaining, pipes, redirection and substitution are not allowed.")

    env = {}
    while parts and "=" in parts[0] and not parts[0].startswith("="):
        key, value = parts.pop(0).split("=", 1)
        if key not in INTEGRATION_ENV or value != "1":
            deny(f"Setting {key} on the command line is not allowed.")
        env[key] = value
    if not parts:
        deny("Empty command.")

    executable, args = parts[0], parts[1:]
    name = Path(executable).name

    if role in {DEVELOPER, VALIDATOR}:
        if name == "go" and go_ok(args, env):
            allow()
        if not env and name == "gofmt" and gofmt_ok(role, args):
            allow()
        if not env and web_ok(name, args):
            allow()

    if role == VALIDATOR and not env:
        if project_path(executable) == INTEGRATION_SCRIPT and go_test_args_ok(args):
            allow()
        if name in {"staticcheck", "govulncheck"} and args == ["./..."]:
            allow()
        if name in {"python3", "python"} and args == ["-m", "unittest", "discover", "-s", HOOK_TESTS]:
            allow()

    if role in {ORCHESTRATOR, CODE_REVIEWER} and not env and name == "git" and git_read_ok(args):
        allow()

    if role == ORCHESTRATOR and not env:
        if name == "git":
            check_git_write(args)
        if orchestrator_read_ok(name, args):
            allow()

    deny(f"Command not permitted for agent role '{role}': {command}")


# --- reading ---------------------------------------------------------------------

def check_read(tool, tool_input):
    pattern = tool_input.get("pattern") if tool == "Glob" else tool_input.get("glob")
    if pattern is not None and (not isinstance(pattern, str) or SECRET_TEXT.search(pattern)):
        deny("Searching secret or protected files is not allowed.")

    path = project_path(tool_input.get("file_path") or tool_input.get("path") or str(ROOT))
    if path is None or not inside(path, ROOT):
        deny("Reading outside the project is not allowed.")
    if is_secret(path):
        deny("Reading secret or protected files is not allowed.")
    allow()


# --- entry point -----------------------------------------------------------------

def main():
    try:
        event = json.load(sys.stdin)
    except Exception:
        deny("The permission hook could not parse its input.")
    if not isinstance(event, dict):
        deny("Invalid hook event.")

    role = event.get("agent_type") or ORCHESTRATOR
    tool = event.get("tool_name")
    tool_input = event.get("tool_input")
    if not isinstance(tool, str) or not isinstance(tool_input, dict):
        deny("Invalid tool name or tool input.")
    if role not in KNOWN_ROLES:
        deny(f"Unknown agent role '{role}'.")

    if tool in EDIT_TOOLS:
        check_edit(role, tool, tool_input)
    if tool in READ_TOOLS:
        check_read(tool, tool_input)
    if tool == "Bash":
        check_bash(role, tool_input.get("command", ""))
    if tool == "PowerShell":
        deny("PowerShell is not permitted for any role.")

    if tool == "Agent":
        if role != ORCHESTRATOR:
            deny("Only the orchestrator starts agents.")
        if tool_input.get("subagent_type") not in SUBAGENT_TYPES:
            deny(f"Subagent type {tool_input.get('subagent_type')!r} is not in the allowlist.")
        allow()

    if tool in ORCHESTRATOR_TOOLS:
        if role == ORCHESTRATOR:
            allow()
        deny(f"Tool '{tool}' is permitted only for the orchestrator.")

    if tool == "SubagentHandback":
        if role in SUBAGENT_TYPES:
            allow()
        deny("Only subagents hand back reports.")

    deny(f"Tool '{tool}' is not explicitly authorized for agent role '{role}'.")


if __name__ == "__main__":
    main()
