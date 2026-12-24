#ifndef DEMO_H
#define DEMO_H
int add(int a, int b);
typedef struct point { int x; int y; } point_t;
enum color { RED, GREEN, BLUE };
#define MAX_POINTS 16
extern int global_count;
#endif
