// Package beanstalkd is the Beanstalkd queue driver for Golara: the source
// framework's BeanstalkdQueue, BeanstalkdJob and BeanstalkdConnector on
// github.com/beanstalkd/go-beanstalk.
//
// Register adds the "beanstalkd" driver to a queue manager:
//
//	beanstalkd.Register(app.Queue())
//
// with a connection configured as the source framework's:
//
//	"beanstalkd": {
//	    "driver":      "beanstalkd",
//	    "host":        "localhost",
//	    "queue":       "default",
//	    "retry_after": 90,
//	    "block_for":   0,
//	}
//
// A queue is a beanstalkd tube. Payloads are the framework's, so jobs
// pushed by the source framework run here and the other way round.
//
// It is a separate Go module, so applications that do not use it do not
// download its client.
package beanstalkd
