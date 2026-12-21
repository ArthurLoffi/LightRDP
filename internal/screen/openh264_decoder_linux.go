//go:build linux && cgo

package screen

/*
#cgo pkg-config: openh264
#include <stdbool.h>
#include <stdint.h>
#include <wels/codec_api.h>
#include <stdlib.h>
#include <string.h>

typedef struct {
	ISVCDecoder *decoder;
	unsigned char *planes[3];
	int width;
	int height;
	int y_stride;
	int uv_stride;
} lrdp_decoder;

static void lrdp_decoder_destroy(lrdp_decoder *d) {
	if (d->decoder != NULL) {
		(*d->decoder)->Uninitialize(d->decoder);
		WelsDestroyDecoder(d->decoder);
	}
	free(d);
}

static lrdp_decoder *lrdp_decoder_new(void) {
	SDecodingParam param;
	int trace_level = WELS_LOG_QUIET;
	lrdp_decoder *d = calloc(1, sizeof(lrdp_decoder));
	if (d == NULL) {
		return NULL;
	}
	if (WelsCreateDecoder(&d->decoder) != 0 || d->decoder == NULL) {
		lrdp_decoder_destroy(d);
		return NULL;
	}
	(*d->decoder)->SetOption(d->decoder, DECODER_OPTION_TRACE_LEVEL, &trace_level);
	memset(&param, 0, sizeof(param));
	param.sVideoProperty.eVideoBsType = VIDEO_BITSTREAM_AVC;
	param.eEcActiveIdc = ERROR_CON_DISABLE;
	if ((*d->decoder)->Initialize(d->decoder, &param) != cmResultSuccess) {
		lrdp_decoder_destroy(d);
		return NULL;
	}
	return d;
}

static int lrdp_decoder_decode(lrdp_decoder *d, const unsigned char *data, int size, int *width, int *height) {
	SBufferInfo info;
	unsigned char *planes[3] = {NULL, NULL, NULL};

	memset(&info, 0, sizeof(info));
	*width = 0;
	*height = 0;
	if ((*d->decoder)->DecodeFrameNoDelay(d->decoder, data, size, planes, &info) != dsErrorFree) {
		return -1;
	}
	if (info.iBufferStatus != 1 || planes[0] == NULL || planes[1] == NULL || planes[2] == NULL) {
		return 0;
	}
	d->planes[0] = planes[0];
	d->planes[1] = planes[1];
	d->planes[2] = planes[2];
	d->width = info.UsrData.sSystemBuffer.iWidth;
	d->height = info.UsrData.sSystemBuffer.iHeight;
	d->y_stride = info.UsrData.sSystemBuffer.iStride[0];
	d->uv_stride = info.UsrData.sSystemBuffer.iStride[1];
	*width = d->width;
	*height = d->height;
	return 1;
}

static uint8_t lrdp_clamp(int value) {
	return value < 0 ? 0 : value > 255 ? 255 : (uint8_t)value;
}

static void lrdp_decoder_to_rgba(lrdp_decoder *d, uint8_t *rgba) {
	for (int row = 0; row < d->height; row++) {
		const unsigned char *y_line = d->planes[0] + (size_t)row * d->y_stride;
		const unsigned char *u_line = d->planes[1] + (size_t)(row / 2) * d->uv_stride;
		const unsigned char *v_line = d->planes[2] + (size_t)(row / 2) * d->uv_stride;
		uint8_t *out = rgba + (size_t)row * d->width * 4;
		for (int col = 0; col < d->width; col++) {
			int c = 298 * (y_line[col] - 16);
			int u = u_line[col / 2] - 128;
			int v = v_line[col / 2] - 128;
			out[col * 4 + 0] = lrdp_clamp((c + 409 * v + 128) >> 8);
			out[col * 4 + 1] = lrdp_clamp((c - 100 * u - 208 * v + 128) >> 8);
			out[col * 4 + 2] = lrdp_clamp((c + 516 * u + 128) >> 8);
			out[col * 4 + 3] = 255;
		}
	}
}
*/
import "C"

import (
	"image"
	"unsafe"
)

type openH264Decoder struct {
	decoder *C.lrdp_decoder
}

func newDecoder() (*openH264Decoder, error) {
	decoder := C.lrdp_decoder_new()
	if decoder == nil {
		return nil, viewerUnavailable("cannot start the H.264 decoder")
	}
	return &openH264Decoder{decoder: decoder}, nil
}

func (d *openH264Decoder) decode(accessUnit []byte) (*image.RGBA, error) {
	if len(accessUnit) == 0 {
		return nil, nil
	}
	if err := checkAccessUnitPictureSize(accessUnit); err != nil {
		return nil, err
	}
	var width, height C.int
	status := C.lrdp_decoder_decode(d.decoder, (*C.uchar)(unsafe.Pointer(&accessUnit[0])), C.int(len(accessUnit)), &width, &height)
	if status < 0 {
		return nil, ErrPictureLost
	}
	if status == 0 {
		return nil, ErrPictureLost
	}
	if err := checkFrameSize(int(width), int(height)); err != nil {
		return nil, viewerUnavailable(err.Error())
	}
	picture := image.NewRGBA(image.Rect(0, 0, int(width), int(height)))
	C.lrdp_decoder_to_rgba(d.decoder, (*C.uint8_t)(unsafe.Pointer(&picture.Pix[0])))
	return picture, nil
}

func (d *openH264Decoder) close() {
	if d.decoder != nil {
		C.lrdp_decoder_destroy(d.decoder)
		d.decoder = nil
	}
}
