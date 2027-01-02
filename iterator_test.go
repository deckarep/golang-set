/*
Open Source Initiative OSI - The MIT License (MIT):Licensing

The MIT License (MIT)
Copyright (c) 2013 - 2022 Ralph Caraveo (deckarep@gmail.com)

Permission is hereby granted, free of charge, to any person obtaining a copy of
this software and associated documentation files (the "Software"), to deal in
the Software without restriction, including without limitation the rights to
use, copy, modify, merge, publish, distribute, sublicense, and/or sell copies
of the Software, and to permit persons to whom the Software is furnished to do
so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
*/

package mapset

import (
	"runtime"
	"sync"
	"testing"
	"time"
)

func Test_IteratorStopConcurrent(t *testing.T) {
	for _, tc := range []struct {
		name   string
		newSet func() Set[int]
	}{
		{"safe", func() Set[int] { return NewSet[int]() }},
		{"unsafe", func() Set[int] { return NewThreadUnsafeSet[int]() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.newSet()
			for i := 0; i < 100; i++ {
				s.Add(i)
			}

			for iter := 0; iter < 50; iter++ {
				it := s.Iterator()
				start := make(chan struct{})
				var wg sync.WaitGroup
				const callers = 8
				wg.Add(callers)
				for g := 0; g < callers; g++ {
					go func() {
						defer wg.Done()
						<-start
						it.Stop()
						select {
						case _, ok := <-it.C:
							if ok {
								t.Error("Stop returned while C still yielded an element")
							}
						default:
							t.Error("Stop returned before C was closed")
						}
					}()
				}
				close(start)
				wg.Wait()
			}
		})
	}
}

func Test_IteratorStopWaitsForClose(t *testing.T) {
	s := NewSet(1, 2, 3)
	ts := s.(*threadSafeSet[int])

	// Hold a read lock via an active iterator.
	blocker := s.Iterator()
	<-blocker.C

	// Queue a writer behind blocker so any new iterator blocks on RLock.
	writerDone := make(chan struct{})
	go func() {
		s.Add(4)
		close(writerDone)
	}()
	for ts.TryRLock() {
		ts.RUnlock()
		runtime.Gosched()
	}

	it := s.Iterator()

	stop1Done := make(chan struct{})
	go func() {
		it.Stop()
		close(stop1Done)
	}()

	// Wait until the first Stop call has closed it.stop and is waiting for it.C to close.
	<-it.stop

	stop2Done := make(chan struct{})
	go func() {
		it.Stop()
		close(stop2Done)
	}()

	var premature bool
	select {
	case <-stop2Done:
		premature = true
	case <-time.After(50 * time.Millisecond):
	}

	// Unblock the writer and iterator so all goroutines finish cleanly.
	blocker.Stop()
	<-writerDone
	<-stop1Done
	<-stop2Done

	if premature {
		t.Fatal("second Stop() returned before iterator channel C was closed")
	}

	select {
	case _, ok := <-it.C:
		if ok {
			t.Fatal("C yielded an element after Stop returned")
		}
	default:
		t.Fatal("C is not closed after Stop returned")
	}

	if !ts.TryLock() {
		t.Fatal("read lock was still held after Stop returned")
	}
	ts.Unlock()
}

func Test_IteratorStopIdempotent(t *testing.T) {
	for _, tc := range []struct {
		name   string
		newSet func() Set[int]
	}{
		{"safe", func() Set[int] { return NewSet(1, 2, 3) }},
		{"unsafe", func() Set[int] { return NewThreadUnsafeSet(1, 2, 3) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.newSet()
			it := s.Iterator()
			it.Stop()
			it.Stop()
			select {
			case _, ok := <-it.C:
				if ok {
					t.Fatal("C yielded an element after Stop")
				}
			default:
				t.Fatal("C is not closed after Stop")
			}
		})
	}

	// Zero-value and nil iterators should not panic on Stop.
	var zero Iterator[int]
	zero.Stop()
	var nilIt *Iterator[int]
	nilIt.Stop()
}
