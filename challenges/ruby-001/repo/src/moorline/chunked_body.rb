# frozen_string_literal: true

module Moorline
  # Decodes a chunked request body (RFC 9112, section 7.1) as it arrives.
  #
  #   chunked-body = *chunk last-chunk trailer-section CRLF
  #   chunk        = chunk-size [ chunk-ext ] CRLF chunk-data CRLF
  #   last-chunk   = 1*("0") [ chunk-ext ] CRLF
  #
  # #read is called once per network read with the buffer and the position
  # where the body bytes start. Decoded data is appended to request.body as
  # soon as it is seen, so the size limit applies while the upload is still
  # coming in.
  class ChunkedBody
    SIZE_LINE = /\A([0-9A-Fa-f]+)[ \t]*(;.*)?\z/m
    TOKEN = "[!#$%&'*+\\-.^_`|~0-9A-Za-z]+"
    EXTENSION = /\G;[ \t]*(#{TOKEN})(?:[ \t]*=[ \t]*(#{TOKEN}|"(?:[^"\\]|\\.)*"))?[ \t]*/
    MAX_SIZE_DIGITS = 15
    # Fields that would change framing or routing if a trailer could set them.
    IGNORED_TRAILERS = %w[content-length transfer-encoding host trailer content-type].freeze

    def initialize(request, limits)
      @request = request
      @limits = limits
      @state = :size
      @size_reader = new_size_reader
      @trailer_reader = nil
      @trailer_bytes = 0
      @received = 0
      # Bytes of the current chunk still to come from later reads: the rest of
      # its data plus its two ending bytes (CR LF).
      @owed = 0
    end

    def done?
      @state == :done
    end

    def read(buf, pos)
      while pos < buf.bytesize && @state != :done
        pos = case @state
              when :size then read_size(buf, pos)
              when :data then read_owed(buf, pos)
              when :trailer then read_trailer(buf, pos)
              end
      end
      pos
    end

    private

    def new_size_reader
      LineReader.new(@limits.chunk_line, BadRequest, "chunk-size line")
    end

    def read_size(buf, pos)
      line, pos = @size_reader.take(buf, pos)
      return pos if line.nil?

      @size_reader = new_size_reader
      size = parse_size_line(line)
      if size.zero?
        @state = :trailer
        @trailer_reader = new_trailer_reader
        return pos
      end

      if @received + size > @limits.body
        raise PayloadTooLarge, "chunked body is over #{@limits.body} bytes"
      end

      @received += size
      start_chunk(buf, pos, size)
    end

    def parse_size_line(line)
      match = SIZE_LINE.match(line)
      raise BadRequest, "invalid chunk-size line" unless match

      digits = match[1]
      raise BadRequest, "chunk size has too many digits" if digits.bytesize > MAX_SIZE_DIGITS

      parse_extensions(match[2]) if match[2]
      digits.to_i(16)
    end

    # text is everything from the first ";" of a chunk-size line.
    def parse_extensions(text)
      at = 0
      while at < text.bytesize
        ext = EXTENSION.match(text, at)
        raise BadRequest, "invalid chunk extension" unless ext && ext.begin(0) == at

        value = ext[2]
        value = value[1..-2].gsub(/\\(.)/, '\1') if value&.start_with?('"')
        @request.chunk_extensions << [ext[1].downcase, value]
        at = ext.end(0)
      end
    end

    # The size line of a chunk has just been read; its data starts at pos.
    def start_chunk(buf, pos, size)
      available = buf.bytesize - pos

      if available >= size + 2
        # The whole chunk and its ending are in this read.
        @request.body << buf.byteslice(pos, size)
        unless buf.byteslice(pos + size, 2) == CRLF
          raise BadRequest, "chunk data is not followed by CRLF"
        end

        return pos + size + 2
      end

      if available == size + 1
        # Everything but the final LF is here.
        @request.body << buf.byteslice(pos, size)
        @owed = 1
        @state = :data
        return buf.bytesize
      end

      @request.body << buf.byteslice(pos, available)
      @owed = size + 2 - available
      @state = :data
      buf.bytesize
    end

    # Continues a chunk whose bytes were cut off at the end of an earlier read.
    def read_owed(buf, pos)
      take = [@owed, buf.bytesize - pos].min
      data_left = @owed - 2
      @request.body << buf.byteslice(pos, [data_left, take].min) if data_left.positive?
      @owed -= take
      @state = :size if @owed.zero?
      pos + take
    end

    def new_trailer_reader
      LineReader.new(@limits.trailer_bytes, HeaderTooLarge, "trailer line")
    end

    def read_trailer(buf, pos)
      line, pos = @trailer_reader.take(buf, pos)
      return pos if line.nil?

      if line.empty?
        @state = :done
        return pos
      end

      @trailer_bytes += line.bytesize + 2
      if @trailer_bytes > @limits.trailer_bytes
        raise HeaderTooLarge, "trailer section is over #{@limits.trailer_bytes} bytes"
      end

      name, value = Headers.parse_field(line)
      @request.trailers.add(name, value) unless IGNORED_TRAILERS.include?(name.downcase)
      pos
    end
  end
end
