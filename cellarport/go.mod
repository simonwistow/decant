module github.com/simonwistow/decant/cellarport

go 1.26.0

toolchain go1.26.11

require github.com/simonwistow/decant v0.0.0

require (
	github.com/fastly/compute-sdk-go v1.11.0
	golang.org/x/text v0.44.0
)

// cellarport always builds against the decant library in the same repository.
replace github.com/simonwistow/decant => ../
