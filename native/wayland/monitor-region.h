#ifndef KRASIS_MONITOR_REGION_H
#define KRASIS_MONITOR_REGION_H

typedef struct {
    gint x, y;
    guint width, height;
} monitor_region;

static gboolean monitor_region_valid(const monitor_region *region) {
    return region->width >= 3 && region->width <= 32767 &&
        region->height >= 3 && region->height <= 32767 &&
        (gint64)region->x + region->width <= G_MAXINT &&
        (gint64)region->y + region->height <= G_MAXINT;
}

#endif
