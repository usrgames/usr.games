// The audio worklet of oto v3.5.1, the library the games play their sound with, kept as a file of
// the site: oto writes it into a blob: script, which a game's page refuses, and play.js loads this in
// its place (#52). From driver_js.go, Copyright 2021 The Oto Authors, under the Apache License 2.0
// in LICENSE.txt beside it. Changed: oto writes the buffer's size and the channels into its script,
// so here the channels come from the node's options and the size from the first chunk the page sends,
// which oto always sends the same size.

class OtoWorkletProcessor extends AudioWorkletProcessor {
	constructor(options) {
		super();
		this.bufferSize_ = 0;
		this.channelCount_ = options.outputChannelCount[0];
		this.buf_ = new Float32Array();
		this.waitRecv_ = false;

		// Receive data from the main thread.
		this.port.onmessage = (event) => {
			const buf = event.data;
			if (!this.bufferSize_) {
				this.bufferSize_ = buf.length / this.channelCount_;
			}
			const newBuf = new Float32Array(this.buf_.length + buf.length);
			newBuf.set(this.buf_);
			newBuf.set(buf, this.buf_.length);
			this.buf_ = newBuf;
			this.waitRecv_ = false;
		}
	}

	process(inputs, outputs, parameters) {
		const output = outputs[0];

		// If the buffer is too short, request more data and return silence.
		if (this.buf_.length < output[0].length*this.channelCount_) {
			if (!this.waitRecv_) {
				this.waitRecv_ = true;
				this.port.postMessage(null);
			}
			for (let i = 0; i < output.length; i++) {
				output[i].fill(0);
			}
			return true;
		}

		// If the buffer is short, request more data.
		if (this.buf_.length < this.bufferSize_*this.channelCount_ / 2 && !this.waitRecv_) {
			this.waitRecv_ = true;
			this.port.postMessage(null);
		}

		for (let i = 0; i < this.channelCount_; i++) {
			for (let j = 0; j < output[i].length; j++) {
				output[i][j] = this.buf_[j*this.channelCount_+i];
			}
		}
		this.buf_ = this.buf_.slice(output[0].length*this.channelCount_);
		return true;
	}
}
registerProcessor('oto-worklet-processor', OtoWorkletProcessor);
