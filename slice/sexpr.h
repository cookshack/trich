/* Minimal S-expression AST, parser, and canonical printer for the v0 text
 * contracts. The printer matches contracts/sexpr.mjs
 * (formatSexpr with maxWidth 72). */
#ifndef TRICH_SLICE_SEXPR_H
#define TRICH_SLICE_SEXPR_H

#include <stddef.h>
#include <stdio.h>

typedef enum {
  SX_ATOM,
  SX_STRING,
  SX_LIST
} SxKind;

typedef struct SxNode SxNode;

struct SxNode {
  SxKind kind;
  char *value;
  SxNode **items;
  int count;
  int cap;
  int line;
  int col;
};

SxNode *sx_atom(const char *value);
SxNode *sx_string(const char *value);
SxNode *sx_list(void);
SxNode *sx_int(long value);

void sx_append(SxNode *list, SxNode *child);
void sx_add_atom(SxNode *list, const char *value);
void sx_add_string(SxNode *list, const char *value);
void sx_add_int(SxNode *list, long value);
void sx_free(SxNode *node);
SxNode *sx_clone(const SxNode *node);

int sx_is_list(const SxNode *node);
int sx_is_atom(const SxNode *node, const char *value);
int sx_is_string(const SxNode *node);
const char *sx_head(const SxNode *node);
const char *sx_string_value(const SxNode *node);

/* Parse a whole file into top-level forms. On error returns 0 and fills err,
 * err_line, err_col (when non-NULL). */
int sx_parse_file(const char *path, SxNode ***out_forms, int *out_count,
                  char *err, size_t err_size, int *err_line, int *err_col);

/* Print one AST node in canonical v0 formatting. */
void sx_print_canonical(FILE *out, const SxNode *root);

#endif
