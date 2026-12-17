PATCH
The SSH client asks for the pinned host key's algorithm, so a server that holds several host keys (a Windows OpenSSH service holds three) is no longer refused as "changed"; a caller that takes no output no longer panics.
