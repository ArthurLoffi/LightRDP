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
	ISVCEncoder *encoder;
	int width;
	int height;
	uint8_t *yuv;
	uint8_t *output;
	size_t output_capacity;
} lrdp_encoder;

static void lrdp_encoder_destroy(lrdp_encoder *e) {
	if (e->encoder != NULL) {
		(*e->encoder)->Uninitialize(e->encoder);
		WelsDestroySVCEncoder(e->encoder);
	}
	free(e->yuv);
	free(e->output);
	free(e);
}

static lrdp_encoder *lrdp_encoder_new(int width, int height, int bitrate, float frame_rate) {
	SEncParamExt param;
	int format = videoFormatI420;
	int trace_level = WELS_LOG_QUIET;
	lrdp_encoder *e = calloc(1, sizeof(lrdp_encoder));
	if (e == NULL) {
		return NULL;
	}
	e->width = width;
	e->height = height;
	e->yuv = malloc((size_t)width * height * 3 / 2);
	if (e->yuv == NULL || WelsCreateSVCEncoder(&e->encoder) != 0 || e->encoder == NULL) {
		lrdp_encoder_destroy(e);
		return NULL;
	}

	(*e->encoder)->SetOption(e->encoder, ENCODER_OPTION_TRACE_LEVEL, &trace_level);
	(*e->encoder)->GetDefaultParams(e->encoder, &param);
	param.iUsageType = SCREEN_CONTENT_REAL_TIME;
	param.iPicWidth = width;
	param.iPicHeight = height;
	param.iTargetBitrate = bitrate;
	param.iMaxBitrate = bitrate;
	param.iRCMode = RC_BITRATE_MODE;
	param.fMaxFrameRate = frame_rate;
	param.iSpatialLayerNum = 1;
	param.iTemporalLayerNum = 1;
	param.uiIntraPeriod = 0;
	param.bEnableFrameSkip = true;
	param.bEnableAdaptiveQuant = false;
	param.bEnableBackgroundDetection = false;
	param.iMultipleThreadIdc = 1;
	param.iEntropyCodingModeFlag = 0;
	param.eSpsPpsIdStrategy = CONSTANT_ID;
	param.sSpatialLayers[0].iVideoWidth = width;
	param.sSpatialLayers[0].iVideoHeight = height;
	param.sSpatialLayers[0].fFrameRate = frame_rate;
	param.sSpatialLayers[0].iSpatialBitrate = bitrate;
	param.sSpatialLayers[0].iMaxSpatialBitrate = bitrate;
	param.sSpatialLayers[0].uiProfileIdc = PRO_BASELINE;
	param.sSpatialLayers[0].sSliceArgument.uiSliceMode = SM_SINGLE_SLICE;

	if ((*e->encoder)->InitializeExt(e->encoder, &param) != cmResultSuccess) {
		lrdp_encoder_destroy(e);
		return NULL;
	}
	(*e->encoder)->SetOption(e->encoder, ENCODER_OPTION_DATAFORMAT, &format);
	return e;
}

static void lrdp_rgbx_to_i420(const uint8_t *pixels, int stride, int rgb_order, int width, int height, uint8_t *yuv) {
	uint8_t *y_plane = yuv;
	uint8_t *u_plane = yuv + width * height;
	uint8_t *v_plane = u_plane + (width / 2) * (height / 2);
	int r_index = rgb_order ? 0 : 2;
	int b_index = rgb_order ? 2 : 0;

	for (int row = 0; row < height; row++) {
		const uint8_t *line = pixels + (size_t)row * stride;
		for (int col = 0; col < width; col++) {
			const uint8_t *p = line + col * 4;
			int r = p[r_index], g = p[1], b = p[b_index];
			y_plane[row * width + col] = (uint8_t)(((66 * r + 129 * g + 25 * b + 128) >> 8) + 16);
		}
	}
	for (int row = 0; row < height / 2; row++) {
		const uint8_t *line0 = pixels + (size_t)(row * 2) * stride;
		const uint8_t *line1 = line0 + stride;
		for (int col = 0; col < width / 2; col++) {
			const uint8_t *p00 = line0 + col * 8, *p01 = p00 + 4;
			const uint8_t *p10 = line1 + col * 8, *p11 = p10 + 4;
			int r = (p00[r_index] + p01[r_index] + p10[r_index] + p11[r_index]) / 4;
			int g = (p00[1] + p01[1] + p10[1] + p11[1]) / 4;
			int b = (p00[b_index] + p01[b_index] + p10[b_index] + p11[b_index]) / 4;
			u_plane[row * (width / 2) + col] = (uint8_t)(((-38 * r - 74 * g + 112 * b + 128) >> 8) + 128);
			v_plane[row * (width / 2) + col] = (uint8_t)(((112 * r - 94 * g - 18 * b + 128) >> 8) + 128);
		}
	}
}

static int lrdp_encoder_encode(lrdp_encoder *e, const uint8_t *pixels, int stride, int rgb_order,
		long long timestamp, uint8_t **output, size_t *output_size) {
	SSourcePicture picture;
	SFrameBSInfo info;
	size_t total = 0;

	*output = NULL;
	*output_size = 0;
	lrdp_rgbx_to_i420(pixels, stride, rgb_order, e->width, e->height, e->yuv);

	memset(&picture, 0, sizeof(picture));
	picture.iColorFormat = videoFormatI420;
	picture.iPicWidth = e->width;
	picture.iPicHeight = e->height;
	picture.iStride[0] = e->width;
	picture.iStride[1] = e->width / 2;
	picture.iStride[2] = e->width / 2;
	picture.pData[0] = e->yuv;
	picture.pData[1] = e->yuv + e->width * e->height;
	picture.pData[2] = picture.pData[1] + (e->width / 2) * (e->height / 2);
	picture.uiTimeStamp = timestamp;

	memset(&info, 0, sizeof(info));
	if ((*e->encoder)->EncodeFrame(e->encoder, &picture, &info) != cmResultSuccess) {
		return -1;
	}
	if (info.eFrameType == videoFrameTypeSkip) {
		return 0;
	}

	for (int layer = 0; layer < info.iLayerNum; layer++) {
		for (int nal = 0; nal < info.sLayerInfo[layer].iNalCount; nal++) {
			total += info.sLayerInfo[layer].pNalLengthInByte[nal];
		}
	}
	if (total == 0) {
		return 0;
	}
	if (e->output_capacity < total) {
		uint8_t *grown = realloc(e->output, total);
		if (grown == NULL) {
			return -1;
		}
		e->output = grown;
		e->output_capacity = total;
	}

	size_t offset = 0;
	for (int layer = 0; layer < info.iLayerNum; layer++) {
		size_t size = 0;
		for (int nal = 0; nal < info.sLayerInfo[layer].iNalCount; nal++) {
			size += info.sLayerInfo[layer].pNalLengthInByte[nal];
		}
		memcpy(e->output + offset, info.sLayerInfo[layer].pBsBuf, size);
		offset += size;
	}
	*output = e->output;
	*output_size = total;
	return 0;
}

static void lrdp_encoder_force_keyframe(lrdp_encoder *e) {
	(*e->encoder)->ForceIntraFrame(e->encoder, true);
}
*/
import "C"

import (
	"time"
	"unsafe"
)

type openH264Encoder struct {
	encoder        *C.lrdp_encoder
	width          int
	height         int
	keyframeNeeded bool
	started        time.Time
}

func NewEncoder() (Encoder, error) {
	return &openH264Encoder{started: time.Now()}, nil
}

func (e *openH264Encoder) Encode(frame Frame) ([]byte, error) {
	width, height := frame.Width&^1, frame.Height&^1
	if err := checkFrameSize(width, height); err != nil {
		return nil, encoderFailed(err.Error())
	}
	if frame.Stride < frame.Width*4 || len(frame.Pixels) < frame.Stride*frame.Height {
		return nil, encoderFailed("invalid frame")
	}
	if e.encoder == nil || e.width != width || e.height != height {
		if e.encoder != nil {
			C.lrdp_encoder_destroy(e.encoder)
			e.encoder = nil
		}
		encoder := C.lrdp_encoder_new(C.int(width), C.int(height), C.int(Bitrate), C.float(FrameRate))
		if encoder == nil {
			return nil, encoderFailed("cannot start the H.264 encoder")
		}
		e.encoder, e.width, e.height = encoder, width, height
		e.keyframeNeeded = false
	}
	if e.keyframeNeeded {
		C.lrdp_encoder_force_keyframe(e.encoder)
		e.keyframeNeeded = false
	}

	rgbOrder := C.int(0)
	if frame.Format == PixelFormatRGBX {
		rgbOrder = 1
	}
	var output *C.uint8_t
	var size C.size_t
	timestamp := C.longlong(time.Since(e.started).Milliseconds())
	if C.lrdp_encoder_encode(e.encoder, (*C.uint8_t)(unsafe.Pointer(&frame.Pixels[0])), C.int(frame.Stride), rgbOrder, timestamp, &output, &size) != 0 {
		return nil, encoderFailed("cannot encode the picture")
	}
	if size == 0 {
		return nil, nil
	}
	return C.GoBytes(unsafe.Pointer(output), C.int(size)), nil
}

func (e *openH264Encoder) ForceKeyframe() {
	e.keyframeNeeded = true
}

func (e *openH264Encoder) Close() error {
	if e.encoder != nil {
		C.lrdp_encoder_destroy(e.encoder)
		e.encoder = nil
	}
	return nil
}
