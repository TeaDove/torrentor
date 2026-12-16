package torrentorservice

import (
	"context"
	"os"

	"github.com/cockroachdb/errors"

	"github.com/teadove/torrentor/internal/dto"
)

func (r *Service) unpackMatroskaAudio(
	ctx context.Context,
	mkvFileEnt *dto.FileEntity,
	stream *dto.Stream,
	audioIdx int,
) error {
	mp4File := mkvFileEnt.LocationInUnpackAsStream(stream, ".ogg")

	_, err := os.Stat(mp4File)
	if err == nil {
		return nil
	}

	err = r.ffmpegService.MKVExportWEBM(ctx, mkvFileEnt.Location(), audioIdx, mp4File)
	if err != nil {
		return errors.Wrap(err, "error converting audio stream")
	}

	return nil
}

func (r *Service) unpackMatroska(
	ctx context.Context,
	mkvFileEnt *dto.FileEntity,
) error {
	filePath := mkvFileEnt.Location()

	err := os.MkdirAll(mkvFileEnt.LocationInUnpack(), os.ModePerm)
	if err != nil {
		return errors.Wrap(err, "error creating file directory")
	}

	metadata, err := r.ffmpegService.ExportMetadata(ctx, filePath)
	if err != nil {
		return errors.Wrap(err, "error exporting metadata")
	}

	audioIdx := 0
	subIdx := 0

	for _, stream := range metadata.Streams {
		switch stream.CodecType {
		case dto.CodecTypeAudio:
			err = r.unpackMatroskaAudio(ctx, mkvFileEnt, &stream, audioIdx)
			if err != nil {
				return errors.Wrap(err, "failed to unpack audio stream")
			}

			audioIdx++
		case dto.CodecTypeSubtitle:
			err = r.ffmpegService.MKVExportSubtitles(
				ctx,
				filePath,
				subIdx,
				mkvFileEnt.LocationInUnpackAsStream(&stream, ".vtt"),
			)
			if err != nil {
				return errors.Wrap(err, "error converting audio stream")
			}

			subIdx++
		default:
			continue
		}
	}

	return nil
}
