"""Find files requested from a shared download folder.

The caller supplies the folder and a file name from a download request.
Names may include subfolders. Return an absolute filesystem path so the
caller can open the selected file.
"""

import os


def resolve(root, requested):
    """Return the absolute path for a requested download.

    root is the shared folder, and requested is the name sent by the user.
    Both arguments can be strings or filesystem path objects.
    """
    root = os.path.abspath(root)
    requested = os.fspath(requested)
    path = os.path.normpath(os.path.join(root, requested))
    return path
