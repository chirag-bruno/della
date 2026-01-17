import { useState } from 'react';
import { useQuery, useMutation, Procedure } from './grpc';
import './App.css';

function App() {
  const [searchQuery, setSearchQuery] = useState('');

  // Daemon status
  const { data: healthData, isLoading: healthLoading } = useQuery(
    Procedure.Health,
    {},
    { refetchInterval: 10000 }
  );
  const { data: versionData } = useQuery(Procedure.GetVersion, {});

  // Collections
  const {
    data: collectionsData,
    isLoading: collectionsLoading,
    refetch: refetchCollections,
  } = useQuery(Procedure.ListCollections, {});

  // Search
  const { data: searchData, isLoading: searchLoading } = useQuery(
    Procedure.GlobalSearch,
    { search_term: searchQuery },
    { enabled: searchQuery.length >= 2 }
  );

  // Mutations
  const linkMutation = useMutation(Procedure.LinkCollection, {
    onSuccess: () => refetchCollections(),
  });
  const unlinkMutation = useMutation(Procedure.UnlinkCollection, {
    onSuccess: () => refetchCollections(),
  });

  const isHealthy = healthData?.healthy;
  const version = versionData?.version;
  const collections = collectionsData?.collections;
  const searchResults = searchData?.items;

  return (
    <div id="App">
      {/* Status bar */}
      <header className="status-bar">
        <span className="status-indicator">
          {healthLoading ? '⏳' : isHealthy ? '🟢' : '🔴'}
          {' '}Daemon {isHealthy ? 'Connected' : 'Disconnected'}
        </span>
        {version && <span className="version">v{version}</span>}
      </header>

      {/* Search */}
      <div className="search-container">
        <input
          type="text"
          placeholder="Search collections..."
          value={searchQuery}
          onChange={(e) => setSearchQuery(e.target.value)}
          className="search-input"
        />
        {searchLoading && <span className="search-loading">Searching...</span>}
      </div>

      {/* Search Results */}
      {searchResults && searchResults.length > 0 && (
        <div className="search-results">
          <h3>Search Results</h3>
          <ul>
            {searchResults.map((result, idx) => (
              <li key={idx}>
                <strong>{result.method}</strong> {result.url}
                <span className="file-path">{result.file_path}</span>
              </li>
            ))}
          </ul>
        </div>
      )}

      {/* Collections */}
      <div className="collections-section">
        <h2>Collections</h2>
        {collectionsLoading ? (
          <p>Loading collections...</p>
        ) : (
          <ul className="collections-list">
            {collections?.map((collection) => (
              <li key={collection.id} className="collection-item">
                <div className="collection-info">
                  <strong>{collection.name}</strong>
                  <span className="collection-path">{collection.path}</span>
                  {collection.summary && (
                    <p className="collection-summary">{collection.summary}</p>
                  )}
                </div>
                <button
                  onClick={() =>
                    collection.id &&
                    unlinkMutation.mutate({ collection_id: collection.id })
                  }
                  disabled={unlinkMutation.isLoading}
                  className="unlink-button"
                >
                  Remove
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>

      {/* Error display */}
      {linkMutation.error && (
        <p className="error">Link error: {linkMutation.error.message}</p>
      )}
      {unlinkMutation.error && (
        <p className="error">Unlink error: {unlinkMutation.error.message}</p>
      )}
    </div>
  );
}

export default App;
