//go:build linux && cgo

package screen

/*
#cgo CFLAGS: -I/usr/include/pipewire-0.3 -I/usr/include/spa-0.2 -D_REENTRANT
#cgo LDFLAGS: -lpipewire-0.3
#include <pipewire/pipewire.h>
#include <spa/param/video/format-utils.h>
#include <spa/param/buffers.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
#include <stdio.h>

typedef struct {
	struct pw_thread_loop *loop;
	struct pw_context *context;
	struct pw_core *core;
	struct pw_stream *stream;
	struct spa_hook core_listener;
	struct spa_hook stream_listener;
	struct spa_video_info_raw format;
	int format_ready;
	int streaming;

	pthread_mutex_t mu;
	uint8_t *frame;
	size_t frame_capacity;
	int width;
	int height;
	int stride;
	uint32_t pixel_format;
	uint64_t sequence;
	int failed;
	char error[128];
} lrdp_capture;

static void lrdp_capture_fail(lrdp_capture *c, const char *message) {
	pthread_mutex_lock(&c->mu);
	if (!c->failed) {
		c->failed = 1;
		snprintf(c->error, sizeof(c->error), "%s", message ? message : "stream error");
	}
	pthread_mutex_unlock(&c->mu);
}

static void lrdp_on_core_error(void *data, uint32_t id, int seq, int res, const char *message) {
	if (id == PW_ID_CORE) {
		lrdp_capture_fail((lrdp_capture *)data, "the screen stream connection failed");
	}
}

static const struct pw_core_events lrdp_core_events = {
	PW_VERSION_CORE_EVENTS,
	.error = lrdp_on_core_error,
};

static void lrdp_on_state_changed(void *data, enum pw_stream_state old, enum pw_stream_state state, const char *error) {
	lrdp_capture *c = data;
	switch (state) {
	case PW_STREAM_STATE_ERROR:
		lrdp_capture_fail(c, "the screen stream failed");
		break;
	case PW_STREAM_STATE_STREAMING:
		c->streaming = 1;
		break;
	case PW_STREAM_STATE_UNCONNECTED:
		if (c->streaming) {
			lrdp_capture_fail(c, "the screen stream stopped");
		}
		break;
	default:
		break;
	}
}

static void lrdp_on_param_changed(void *data, uint32_t id, const struct spa_pod *param) {
	lrdp_capture *c = data;
	uint32_t media_type, media_subtype;
	uint8_t buffer[256];
	struct spa_pod_builder builder = SPA_POD_BUILDER_INIT(buffer, sizeof(buffer));
	const struct spa_pod *params[1];

	if (param == NULL || id != SPA_PARAM_Format) {
		return;
	}
	if (spa_format_parse(param, &media_type, &media_subtype) < 0 ||
		media_type != SPA_MEDIA_TYPE_video || media_subtype != SPA_MEDIA_SUBTYPE_raw) {
		return;
	}
	if (spa_format_video_raw_parse(param, &c->format) < 0) {
		lrdp_capture_fail(c, "unsupported screen format");
		return;
	}
	c->format_ready = 1;

	params[0] = spa_pod_builder_add_object(&builder,
		SPA_TYPE_OBJECT_ParamBuffers, SPA_PARAM_Buffers,
		SPA_PARAM_BUFFERS_dataType, SPA_POD_Int((1 << SPA_DATA_MemPtr) | (1 << SPA_DATA_MemFd)));
	pw_stream_update_params(c->stream, params, 1);
}

static void lrdp_on_process(void *data) {
	lrdp_capture *c = data;
	struct pw_buffer *b = pw_stream_dequeue_buffer(c->stream);
	if (b == NULL) {
		return;
	}

	struct spa_buffer *buf = b->buffer;
	struct spa_data *d = &buf->datas[0];
	if (c->format_ready && buf->n_datas > 0 && d->data != NULL && d->chunk != NULL &&
		(d->chunk->flags & SPA_CHUNK_FLAG_CORRUPTED) == 0) {
		int width = (int)c->format.size.width;
		int height = (int)c->format.size.height;
		int stride = d->chunk->stride > 0 ? d->chunk->stride : width * 4;
		size_t size = (size_t)stride * (size_t)height;
		uint32_t offset = d->chunk->offset % (d->maxsize > 0 ? d->maxsize : 1);

		if (width > 0 && height > 0 && stride >= width * 4 && offset + size <= d->maxsize) {
			pthread_mutex_lock(&c->mu);
			if (c->frame_capacity < size) {
				uint8_t *grown = realloc(c->frame, size);
				if (grown != NULL) {
					c->frame = grown;
					c->frame_capacity = size;
				}
			}
			if (c->frame_capacity >= size) {
				memcpy(c->frame, (uint8_t *)d->data + offset, size);
				c->width = width;
				c->height = height;
				c->stride = stride;
				c->pixel_format = c->format.format;
				c->sequence++;
			}
			pthread_mutex_unlock(&c->mu);
		}
	}
	pw_stream_queue_buffer(c->stream, b);
}

static const struct pw_stream_events lrdp_stream_events = {
	PW_VERSION_STREAM_EVENTS,
	.state_changed = lrdp_on_state_changed,
	.param_changed = lrdp_on_param_changed,
	.process = lrdp_on_process,
};

static void lrdp_capture_destroy(lrdp_capture *c) {
	if (c->loop != NULL) {
		pw_thread_loop_lock(c->loop);
		if (c->stream != NULL) {
			pw_stream_destroy(c->stream);
		}
		if (c->core != NULL) {
			pw_core_disconnect(c->core);
		}
		pw_thread_loop_unlock(c->loop);
		pw_thread_loop_stop(c->loop);
		if (c->context != NULL) {
			pw_context_destroy(c->context);
		}
		pw_thread_loop_destroy(c->loop);
	}
	pthread_mutex_destroy(&c->mu);
	free(c->frame);
	free(c);
}

static lrdp_capture *lrdp_capture_new(int fd, uint32_t node_id) {
	uint8_t buffer[1024];
	struct spa_pod_builder builder = SPA_POD_BUILDER_INIT(buffer, sizeof(buffer));
	const struct spa_pod *params[1];
	lrdp_capture *c;

	pw_init(NULL, NULL);
	c = calloc(1, sizeof(lrdp_capture));
	if (c == NULL) {
		close(fd);
		return NULL;
	}
	pthread_mutex_init(&c->mu, NULL);

	c->loop = pw_thread_loop_new("lightrdp-capture", NULL);
	if (c->loop == NULL) {
		close(fd);
		lrdp_capture_destroy(c);
		return NULL;
	}
	c->context = pw_context_new(pw_thread_loop_get_loop(c->loop), NULL, 0);
	if (c->context == NULL || pw_thread_loop_start(c->loop) < 0) {
		close(fd);
		lrdp_capture_destroy(c);
		return NULL;
	}

	pw_thread_loop_lock(c->loop);
	c->core = pw_context_connect_fd(c->context, fd, NULL, 0);
	if (c->core == NULL) {
		pw_thread_loop_unlock(c->loop);
		lrdp_capture_destroy(c);
		return NULL;
	}
	pw_core_add_listener(c->core, &c->core_listener, &lrdp_core_events, c);

	c->stream = pw_stream_new(c->core, "lightrdp",
		pw_properties_new(PW_KEY_MEDIA_TYPE, "Video", PW_KEY_MEDIA_CATEGORY, "Capture", PW_KEY_MEDIA_ROLE, "Screen", NULL));
	if (c->stream == NULL) {
		pw_thread_loop_unlock(c->loop);
		lrdp_capture_destroy(c);
		return NULL;
	}
	pw_stream_add_listener(c->stream, &c->stream_listener, &lrdp_stream_events, c);

	params[0] = spa_pod_builder_add_object(&builder,
		SPA_TYPE_OBJECT_Format, SPA_PARAM_EnumFormat,
		SPA_FORMAT_mediaType, SPA_POD_Id(SPA_MEDIA_TYPE_video),
		SPA_FORMAT_mediaSubtype, SPA_POD_Id(SPA_MEDIA_SUBTYPE_raw),
		SPA_FORMAT_VIDEO_format, SPA_POD_CHOICE_ENUM_Id(5,
			SPA_VIDEO_FORMAT_BGRx, SPA_VIDEO_FORMAT_BGRx, SPA_VIDEO_FORMAT_BGRA,
			SPA_VIDEO_FORMAT_RGBx, SPA_VIDEO_FORMAT_RGBA),
		SPA_FORMAT_VIDEO_size, SPA_POD_CHOICE_RANGE_Rectangle(
			&SPA_RECTANGLE(1920, 1080), &SPA_RECTANGLE(2, 2), &SPA_RECTANGLE(7680, 4320)),
		SPA_FORMAT_VIDEO_framerate, SPA_POD_CHOICE_RANGE_Fraction(
			&SPA_FRACTION(30, 1), &SPA_FRACTION(0, 1), &SPA_FRACTION(1000, 1)));

	if (pw_stream_connect(c->stream, PW_DIRECTION_INPUT, node_id,
			PW_STREAM_FLAG_AUTOCONNECT | PW_STREAM_FLAG_MAP_BUFFERS, params, 1) < 0) {
		pw_thread_loop_unlock(c->loop);
		lrdp_capture_destroy(c);
		return NULL;
	}
	pw_thread_loop_unlock(c->loop);
	return c;
}

static int lrdp_capture_take(lrdp_capture *c, uint64_t last_sequence, uint8_t *dst, size_t capacity,
		int *width, int *height, int *stride, int *rgb_order, uint64_t *sequence, char *error, size_t error_capacity) {
	int status = 0;
	pthread_mutex_lock(&c->mu);
	if (c->failed) {
		snprintf(error, error_capacity, "%s", c->error);
		status = -1;
	} else if (c->sequence != last_sequence) {
		size_t size = (size_t)c->stride * (size_t)c->height;
		*width = c->width;
		*height = c->height;
		*stride = c->stride;
		*rgb_order = c->pixel_format == SPA_VIDEO_FORMAT_RGBx || c->pixel_format == SPA_VIDEO_FORMAT_RGBA;
		*sequence = c->sequence;
		if (capacity < size) {
			status = -2;
		} else {
			memcpy(dst, c->frame, size);
			status = 1;
		}
	}
	pthread_mutex_unlock(&c->mu);
	return status;
}
*/
import "C"

import (
	"context"
	"sync"
	"time"
	"unsafe"
)

const firstFrameTimeout = 10 * time.Second

type pipeWireCapturer struct {
	cast     *screenCast
	capture  *C.lrdp_capture
	ticker   *time.Ticker
	started  time.Time
	sequence C.uint64_t
	pixels   []byte
	frame    Frame
	close    sync.Once
}

func newPipeWireCapturer(cast *screenCast) (*pipeWireCapturer, error) {
	capture := C.lrdp_capture_new(C.int(cast.takeFD()), C.uint32_t(cast.nodeID))
	if capture == nil {
		return nil, captureUnavailable("cannot start the screen stream")
	}
	return &pipeWireCapturer{
		cast:    cast,
		capture: capture,
		ticker:  time.NewTicker(FrameInterval),
		started: time.Now(),
	}, nil
}

func (c *pipeWireCapturer) Next(ctx context.Context) (Frame, error) {
	for {
		select {
		case <-ctx.Done():
			return Frame{}, ctx.Err()
		case <-c.ticker.C:
		}

		status, err := c.take()
		if err != nil {
			return Frame{}, err
		}
		if status == 0 && c.frame.Width == 0 {
			if time.Since(c.started) > firstFrameTimeout {
				return Frame{}, captureUnavailable("no picture from the screen stream")
			}
			continue
		}
		return c.frame, nil
	}
}

func (c *pipeWireCapturer) take() (int, error) {
	var width, height, stride, rgbOrder C.int
	var sequence C.uint64_t
	var message [128]C.char

	for {
		var dst *C.uint8_t
		if len(c.pixels) > 0 {
			dst = (*C.uint8_t)(unsafe.Pointer(&c.pixels[0]))
		}
		status := C.lrdp_capture_take(c.capture, c.sequence, dst, C.size_t(len(c.pixels)),
			&width, &height, &stride, &rgbOrder, &sequence, &message[0], C.size_t(len(message)))
		switch status {
		case -1:
			return 0, captureUnavailable(C.GoString(&message[0]))
		case -2:
			c.pixels = make([]byte, int(stride)*int(height))
			continue
		case 1:
			if err := checkFrameSize(int(width), int(height)); err != nil {
				return 0, captureUnavailable(err.Error())
			}
			c.sequence = sequence
			format := PixelFormatBGRX
			if rgbOrder != 0 {
				format = PixelFormatRGBX
			}
			c.frame = Frame{
				Width:  int(width),
				Height: int(height),
				Stride: int(stride),
				Format: format,
				Pixels: c.pixels[:int(stride)*int(height)],
			}
		}
		return int(status), nil
	}
}

func (c *pipeWireCapturer) Close() error {
	c.close.Do(func() {
		c.ticker.Stop()
		C.lrdp_capture_destroy(c.capture)
		c.cast.close()
	})
	return nil
}
