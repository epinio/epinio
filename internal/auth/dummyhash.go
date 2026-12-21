// Copyright © 2021 - 2026 KRUMWARE LLC
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//     http://www.apache.org/licenses/LICENSE-2.0
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package auth

import (
	"sync"

	"golang.org/x/crypto/bcrypt"
)

var (
	dummyPasswordHash []byte
	dummyHashOnce     sync.Once
)

// DummyPasswordHash returns a bcrypt hash used only to equalize timing when a
// username does not exist. The compared password is irrelevant.
func DummyPasswordHash() []byte {
	dummyHashOnce.Do(func() {
		hash, err := bcrypt.GenerateFromPassword([]byte("epinio-timing-dummy"), bcrypt.DefaultCost)
		if err != nil {
			panic(err)
		}
		dummyPasswordHash = hash
	})
	return dummyPasswordHash
}
