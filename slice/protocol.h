/* Headless line-delimited JSON protocol over stdio (M2-T0).
 *
 * One JSON request object per line on stdin, one JSON response object per
 * line on stdout. The protocol uses the same slice event path, path
 * validation, and canonical state/frame builders as scenario mode. */
#ifndef TRICH_SLICE_PROTOCOL_H
#define TRICH_SLICE_PROTOCOL_H

/* Run until stdin EOF. work_arg is the workspace root; NULL creates a
 * temporary workspace removed on exit (same behaviour as scenario mode).
 * Returns process exit status (0 on clean EOF, 2 on setup failure). */
int slice_protocol_run(const char *work_arg);

#endif
