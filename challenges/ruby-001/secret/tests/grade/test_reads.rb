# frozen_string_literal: true

require "tidewell"

# Hidden suite: the same bytes must get the same answer however they are split
# into reads. Every case is first run in one read; each split must match it.
class MoorlineReadsTest < Minitest::Test
  HEAD = "POST /v1/readings HTTP/1.1\r\nHost: station\r\nContent-Type: text/csv\r\n" \
         "Transfer-Encoding: chunked\r\n\r\n".b

  # [name, body, decoded body, trailers]
  VALID = [
    ["one chunk", "5\r\nhello\r\n0\r\n\r\n", "hello", []],
    ["two chunks, hex sizes", "3\r\nabc\r\nA\r\n0123456789\r\nf\r\nfifteen bytes!!\r\n0\r\n\r\n",
     "abc0123456789fifteen bytes!!", []],
    ["CR and LF inside the data", "6\r\na\r\nb\rc\r\n1\r\n\n\r\n2\r\n\r\r\r\n0\r\n\r\n", "a\r\nb\rc\n\r\r", []],
    ["one-byte chunks", "1\r\nx\r\n1\r\n\r\r\n1\r\nz\r\n0\r\n\r\n", "x\rz", []],
    ["leading zeros", "005\r\nhello\r\n000\r\n\r\n", "hello", []],
    ["extensions", "5;name=gauge\r\nhello\r\n3 ; q=\"a;b\" ;z\r\nxyz\r\n0;end\r\n\r\n", "helloxyz", []],
    ["trailers", "4\r\nwave\r\n0\r\nX-Gauge-Battery: 87\r\nX-Checksum: 1f2e\r\n\r\n", "wave",
     [["X-Gauge-Battery", "87"], ["X-Checksum", "1f2e"]]],
    ["readings batch", "17;seq=4\r\nTW-101,1767225600,1532\n\r\n17\r\nTW-101,1767226200,1548\n\r\n" \
                       "0\r\nX-Gauge-Battery: 91\r\n\r\n",
     "TW-101,1767225600,1532\nTW-101,1767226200,1548\n", [["X-Gauge-Battery", "91"]]],
  ].freeze

  # Chunk data not followed by CR LF.
  MALFORMED_ENDINGS = [
    ["two stray bytes", "5\r\nhelloXX0\r\n\r\n"],
    ["CR then a wrong byte", "5\r\nhello\rY0\r\n\r\n"],
    ["wrong byte then LF", "5\r\nhelloX\n0\r\n\r\n"],
    ["LF alone", "5\r\nhello\n0\r\n\r\n"],
    ["no ending", "5\r\nhello0\r\n\r\n"],
    ["CR CR", "5\r\nhello\r\r\n0\r\n\r\n"],
    ["second chunk", "3\r\nabc\r\n4\r\nwave!!0\r\n\r\n"],
    ["one-byte chunk", "1\r\nxY\n0\r\n\r\n"],
    ["data longer than its size", "3\r\nabcd\r\n0\r\n\r\n"],
    ["before trailers", "4\r\nwaveZZ0\r\nX-Gauge-Battery: 87\r\n\r\n"],
    ["chunk after a good one", "5\r\nhello\r\n5\r\nworld\n\r0\r\n\r\n"],
  ].freeze

  # Bodies that are malformed in other ways: whatever one read answers, every split must answer.
  OTHER_MALFORMED = [
    ["size not hex", "5\r\nhello\r\nzz\r\nab\r\n0\r\n\r\n"],
    ["empty extension name", "5;=x\r\nhello\r\n0\r\n\r\n"],
    ["trailer without colon", "5\r\nhello\r\n0\r\nX-Gauge-Battery 87\r\n\r\n"],
    ["size line without CR", "5\nhello\r\n0\r\n\r\n"],
  ].freeze

  def limits(body: 1 << 20, chunk_line: 256)
    Moorline::Limits.new(body: body, chunk_line: chunk_line)
  end

  # Feeds each read in turn. The outcome lists every request returned (body and
  # trailers) and the status of the error that stopped it, if any.
  def outcome(reads, limits = self.limits)
    connection = Moorline::Connection.new(limits: limits)
    events = []
    reads.each do |data|
      request = connection.feed(data)
      events << [:request, request.body, request.trailers.to_a] if request
    end
    events
  rescue Moorline::Error => error
    events << [:error, error.status]
  end

  def two_read_splits(bytes)
    (1...bytes.bytesize).map { |i| [bytes.byteslice(0, i), bytes.byteslice(i, bytes.bytesize - i)] }
  end

  # Every pair of cut points from the end of the head on, so both cuts can
  # fall anywhere in the body.
  def three_read_splits(bytes)
    first = HEAD.bytesize - 1
    splits = []
    (first...bytes.bytesize - 1).each do |i|
      (i + 1...bytes.bytesize).each do |j|
        splits << [bytes.byteslice(0, i), bytes.byteslice(i, j - i), bytes.byteslice(j, bytes.bytesize - j)]
      end
    end
    splits
  end

  def byte_by_byte(bytes)
    [bytes.each_byte.map { |byte| byte.chr.b }]
  end

  def assert_same_in_splits(name, bytes, splits, limits = self.limits)
    expected = outcome([bytes], limits)
    splits.each do |reads|
      got = outcome(reads, limits)
      next if got == expected

      flunk "#{name}: #{describe(reads)} gave #{got.inspect[0, 300]}, one read gave #{expected.inspect[0, 300]}"
    end
  end

  # Where the reads were cut, counted in bytes from the start of the body.
  def describe(reads)
    cuts = reads[0..-2].each_with_object([0]) { |data, ends| ends << ends.last + data.bytesize }.drop(1)
    body_cuts = cuts.map { |cut| cut - HEAD.bytesize }
    return "byte-by-byte reads" if reads.size > 3 && reads.all? { |data| data.bytesize == 1 }

    "reads cut at body offsets #{body_cuts.inspect} (#{reads.map(&:inspect).join(' + ').then { |text| text.size > 200 ? "...#{text[-200..]}" : text }})"
  end

  def request_bytes(body)
    HEAD + body.b
  end

  def assert_rejected(name, bytes, splits)
    assert_equal [[:error, 400]], outcome([bytes]), "#{name}: one read"
    assert_same_in_splits(name, bytes, splits)
  end

  def test_malformed_endings_rejected_in_every_two_read_split
    MALFORMED_ENDINGS.each do |name, body|
      bytes = request_bytes(body)
      assert_rejected(name, bytes, two_read_splits(bytes))
    end
  end

  def test_malformed_endings_rejected_in_three_read_splits
    MALFORMED_ENDINGS.each do |name, body|
      bytes = request_bytes(body)
      assert_rejected(name, bytes, three_read_splits(bytes))
    end
  end

  def test_malformed_endings_rejected_byte_by_byte
    MALFORMED_ENDINGS.each do |name, body|
      bytes = request_bytes(body)
      assert_rejected(name, bytes, byte_by_byte(bytes))
    end
  end

  def test_reads_cut_inside_a_chunk_ending
    good = request_bytes("5\r\nhello\r\n0\r\n\r\n")
    cr = HEAD.bytesize + 8 # the CR after hello
    assert_same_in_splits("valid, cut between CR and LF", good, [[good.byteslice(0, cr + 1), good.byteslice(cr + 1..)]])
    assert_same_in_splits("valid, cut before CR", good, [[good.byteslice(0, cr), good.byteslice(cr..)]])
    assert_same_in_splits("valid, CR alone", good, [[good.byteslice(0, cr), good.byteslice(cr, 1), good.byteslice(cr + 1..)]])
    {
      "CR then a wrong byte" => "5\r\nhello\rY0\r\n\r\n",
      "wrong byte then LF" => "5\r\nhelloX\n0\r\n\r\n",
      "two stray bytes" => "5\r\nhelloXX0\r\n\r\n",
    }.each do |name, body|
      bytes = request_bytes(body)
      reads = [[bytes.byteslice(0, cr + 1), bytes.byteslice(cr + 1..)],
               [bytes.byteslice(0, cr), bytes.byteslice(cr..)],
               [bytes.byteslice(0, cr), bytes.byteslice(cr, 1), bytes.byteslice(cr + 1..)],
               [bytes.byteslice(0, cr - 2), bytes.byteslice(cr - 2, 3), bytes.byteslice(cr + 1..)]]
      assert_rejected(name, bytes, reads)
    end
  end

  def test_valid_uploads_same_in_every_two_read_split
    VALID.each do |name, body, decoded, trailers|
      bytes = request_bytes(body)
      assert_equal decoded.b, outcome([bytes]).dig(0, 1), "#{name}: one read"
      assert_equal trailers, outcome([bytes]).dig(0, 2), "#{name}: one read"
      assert_same_in_splits(name, bytes, two_read_splits(bytes))
    end
  end

  def test_valid_uploads_same_in_three_read_splits
    VALID.each do |name, body, decoded, _trailers|
      bytes = request_bytes(body)
      assert_equal decoded.b, outcome([bytes]).dig(0, 1), "#{name}: one read"
      assert_same_in_splits(name, bytes, three_read_splits(bytes))
    end
  end

  def test_valid_uploads_same_byte_by_byte
    VALID.each do |name, body, decoded, _trailers|
      bytes = request_bytes(body)
      assert_equal decoded.b, outcome([bytes]).dig(0, 1), "#{name}: one read"
      assert_same_in_splits(name, bytes, byte_by_byte(bytes))
    end
  end

  def test_extensions_and_trailers_kept_in_every_split
    bytes = request_bytes("5;name=gauge\r\nhello\r\n3 ; q=\"a;b\" ;z\r\nxyz\r\n0;end\r\nX-Gauge-Battery: 87\r\n\r\n")
    request = Moorline::Connection.new.feed(bytes)
    assert_equal "helloxyz", request.body
    assert_equal [["X-Gauge-Battery", "87"]], request.trailers.to_a
    assert_equal [["name", "gauge"], ["q", "a;b"], ["z", nil], ["end", nil]], request.chunk_extensions
    assert_same_in_splits("extensions and trailers", bytes, two_read_splits(bytes) + byte_by_byte(bytes))
  end

  def test_other_bodies_same_in_every_split
    OTHER_MALFORMED.each do |name, body|
      bytes = request_bytes(body)
      assert_same_in_splits(name, bytes, two_read_splits(bytes) + byte_by_byte(bytes))
    end
    # Chunk-size lines of exactly the line limit (16 bytes) and one byte over it.
    [["size line at its limit", "5;gauge=TW-10112\r\nhello\r\n0\r\n\r\n"],
     ["size line over its limit", "5;gauge=TW-101123\r\nhello\r\n0\r\n\r\n"]].each do |name, body|
      bytes = request_bytes(body)
      assert_same_in_splits(name, bytes, two_read_splits(bytes) + byte_by_byte(bytes), limits(chunk_line: 16))
    end
  end

  def test_size_limit_in_every_split
    over = request_bytes("5\r\nhello\r\n5\r\nworld\r\n0\r\n\r\n")
    assert_equal [[:error, 413]], outcome([over], limits(body: 9))
    assert_same_in_splits("over the limit", over, two_read_splits(over) + byte_by_byte(over), limits(body: 9))
    assert_equal [[:request, "helloworld".b, []]], outcome([over], limits(body: 10))
    assert_same_in_splits("at the limit", over, two_read_splits(over) + byte_by_byte(over), limits(body: 10))
  end

  def test_oversized_upload_refused_before_it_ends
    # The rest of the upload (its last chunk) never arrives.
    started = request_bytes("5\r\nhello\r\n5\r\nworld\r\n")
    (two_read_splits(started) + byte_by_byte(started)).each do |reads|
      assert_equal [[:error, 413]], outcome(reads, limits(body: 9)),
                   describe(reads)
    end
  end

  def test_session_gives_the_same_status_for_every_split
    batch = "TW-101,1767225600,1532\nTW-101,1767226200,1548\n"
    size = batch.bytesize.to_s(16)
    {
      200 => request_bytes("#{size}\r\n#{batch}\r\n0\r\n\r\n"),
      400 => request_bytes("#{size}\r\n#{batch}XX0\r\n\r\n"),
    }.each do |status, bytes|
      (two_read_splits(bytes) + byte_by_byte(bytes)).each do |reads|
        app = Tidewell::IngestApp.new
        session = Moorline::Session.new(app)
        responses = reads.flat_map { |data| session.receive(data) }
        assert_equal [status], responses.map(&:status), describe(reads)
        assert_equal(status == 200 ? 2 : 0, app.store.count)
      end
    end
  end
end
