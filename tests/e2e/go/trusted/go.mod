module example.test/trusted-harness

go 1.24

require example.test/candidate v0.0.0

replace example.test/candidate => /workspace/candidate
