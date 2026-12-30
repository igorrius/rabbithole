# rabbithole for VS Code

Review a branch, a commit or a merge request in a tab of the editor, by following the code from its entry points instead of a list of files. The review is that of [rabbithole](https://github.com/igorrius/rabbithole): routes, call graph, markers, comments and, if you want one, an AI guide.

## What you need

The `rabbithole` program, version 0.74 or newer, and `git`. The extension starts the program for you; if it is not installed, it offers the command that does it. Linux and macOS.

## How to use it

- **Review this branch**: the button in the title of Source Control, or `rabbithole: Review This Branch` in the Command Palette. The branch is compared with the default branch of the remote, together with what you have not committed.
- **Something else**: `rabbithole: Review a Range, Commit or Merge Request...` takes `main..feature/x`, a commit, or a link to GitLab or GitHub.
- **From the review to the code**: press `O` or `F4`, or the arrow at the top right. The line opens in the editor, also when your working copy has other changes above it.
- **From the code to the review**: `Ctrl+Alt+U` (`Cmd+Alt+U` on macOS) or **Show This Line in the Review** in the context menu. The review keeps the path you took: `Alt+←` leads back.

Closing the tab ends the program. Comments, also one you have not finished, reviewed marks and your place are kept, and are the same as in the browser.

Keys the review does not use, such as `Ctrl+Shift+P` or `Ctrl+Tab`, go to the editor.

## Settings

`rabbithole.path`: where the program is, if it is neither on `PATH` nor in `~/.local/bin`.

## Privacy

The extension sends nothing anywhere. It talks to the program on your computer; what the program does is described [in its documentation](https://github.com/igorrius/rabbithole#readme).
