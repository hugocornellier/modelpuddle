# frozen_string_literal: true

# Tidewell is the base station that collects water level readings from tide
# gauges in the field. Gauges upload batches over cellular links to the
# station's HTTP endpoint, served by Moorline.
module Tidewell
end

require "moorline"
require "tidewell/readings"
require "tidewell/store"
require "tidewell/ingest_app"
